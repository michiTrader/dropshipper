package realworker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const (
	CatalogEndpoint       = "/v1/catalog"
	ContactsEndpoint      = "/v1/contacts"
	ConversationEndpoint  = "/v1/conversation"
	ProductActiveEndpoint = "/v1/catalog/active"
	WorkerIdentityHeader  = "X-Dropshipper-Worker"
	PageSize              = 50
	maxOffset             = 100000
	maxResponseBytes      = 512 * 1024
)

var (
	ErrWorkerNotFound = errors.New("worker resource not found")
	phonePattern      = regexp.MustCompile(`^[A-Za-z0-9+_.@:-]{1,128}$`)
	skuPattern        = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
)

func ValidOffset(offset int) bool  { return offset >= 0 && offset <= maxOffset }
func ValidPhone(phone string) bool { return phonePattern.MatchString(phone) }
func ValidSKU(sku string) bool     { return skuPattern.MatchString(sku) }

type CatalogProduct struct {
	SKU         string `json:"sku"`
	Name        string `json:"nombre"`
	Category    string `json:"categoria"`
	Description string `json:"descripcion"`
	Active      bool   `json:"activo"`
	Price       int64  `json:"precio"`
}
type CatalogSnapshot struct {
	Worker   string           `json:"worker"`
	Products []CatalogProduct `json:"productos"`
	More     bool             `json:"mas"`
}
type ContactPreview struct {
	Phone    string `json:"phone"`
	Name     string `json:"nombre"`
	Stage    string `json:"estado"`
	Preview  string `json:"resumen"`
	Unread   int    `json:"no_leidos"`
	Archived bool   `json:"archivado"`
	Paused   bool   `json:"pausada"`
}
type ContactsSnapshot struct {
	Worker   string           `json:"worker"`
	Contacts []ContactPreview `json:"contactos"`
	More     bool             `json:"mas"`
}
type ConversationMessage struct {
	ID        int64     `json:"id"`
	Direction string    `json:"direccion"`
	Sender    string    `json:"emisor"`
	Kind      string    `json:"tipo"`
	Text      string    `json:"texto"`
	CreatedAt time.Time `json:"fecha"`
}
type ConversationSnapshot struct {
	Worker   string                `json:"worker"`
	Contact  ContactPreview        `json:"contacto"`
	Messages []ConversationMessage `json:"mensajes"`
	More     bool                  `json:"mas"`
}
type ProductActiveSnapshot struct {
	Worker string `json:"worker"`
	SKU    string `json:"sku"`
	Active bool   `json:"activo"`
}

func clipped(s string, max int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
func projectContact(c store.Contact) ContactPreview {
	return ContactPreview{Phone: c.Phone, Name: clipped(c.Name, 240), Stage: clipped(c.Stage, 40),
		Preview: clipped(c.LastPreview, 256), Unread: c.Unread, Archived: c.Archived, Paused: c.AIPaused}
}

func catalogPage(ctx context.Context, id string, st *store.Store, offset int) (CatalogSnapshot, error) {
	v := CatalogSnapshot{Worker: id, Products: make([]CatalogProduct, 0, PageSize)}
	rows, err := st.WorkerProductPage(ctx, offset, PageSize+1)
	if err != nil {
		return v, err
	}
	v.More = len(rows) > PageSize && offset+PageSize <= maxOffset
	for i, r := range rows {
		if i == PageSize {
			break
		}
		sku := r.SKU
		if !ValidSKU(sku) {
			sku = ""
		}
		v.Products = append(v.Products, CatalogProduct{SKU: sku, Name: clipped(r.Name, 240), Category: clipped(r.Category, 160), Description: clipped(r.Description, 1000), Active: r.Active, Price: r.Price})
	}
	return v, nil
}
func contactsPage(ctx context.Context, id string, st *store.Store, offset int, archived bool) (ContactsSnapshot, error) {
	v := ContactsSnapshot{Worker: id, Contacts: make([]ContactPreview, 0, PageSize)}
	rows, err := st.SearchContacts(ctx, archived, "", PageSize+1, offset)
	if err != nil {
		return v, err
	}
	v.More = len(rows) > PageSize && offset+PageSize <= maxOffset
	for i, r := range rows {
		if i == PageSize {
			break
		}
		if !ValidPhone(r.Phone) {
			continue
		}
		v.Contacts = append(v.Contacts, projectContact(r))
	}
	return v, nil
}
func conversationPage(ctx context.Context, id string, st *store.Store, phone string, before int64) (ConversationSnapshot, error) {
	v := ConversationSnapshot{Worker: id, Messages: make([]ConversationMessage, 0, PageSize)}
	c, err := st.GetContact(ctx, phone)
	if err != nil {
		return v, err
	}
	v.Contact = projectContact(c)
	rows, err := st.ChatMessagePage(ctx, phone, before, 0, PageSize+1)
	if err != nil {
		return v, err
	}
	v.More = len(rows) > PageSize
	if v.More {
		rows = rows[1:]
	}
	for _, r := range rows {
		text := r.Body
		if r.Kind != "text" {
			// Only text or transcript belongs in this bounded view; never expose
			// media paths, provider IDs, filenames, transcripts of other contacts.
			if r.Kind == "audio" && r.Transcript != "" {
				text = r.Transcript
			} else {
				text = "[Archivo no incluido]"
			}
		}
		v.Messages = append(v.Messages, ConversationMessage{ID: r.ID, Direction: clipped(r.Direction, 16), Sender: clipped(r.Sender, 24), Kind: clipped(r.Kind, 32), Text: clipped(text, 1000), CreatedAt: r.CreatedAt})
	}
	return v, nil
}
func strictQuery(r *http.Request, keys ...string) (url.Values, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != len(keys) {
		return nil, false
	}
	for _, key := range keys {
		if len(q[key]) != 1 {
			return nil, false
		}
	}
	return q, true
}
func parseOffset(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && ValidOffset(n) && strconv.Itoa(n) == s
}
func parseBefore(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0 && strconv.FormatInt(n, 10) == s
}
func operationResponse(w http.ResponseWriter, v any, err error) {
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "not found", 404)
		} else {
			http.Error(w, "worker resource unavailable", 503)
		}
		return
	}
	body, err := json.Marshal(v)
	if err != nil || len(body) > maxResponseBytes {
		http.Error(w, "worker resource unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

type activeRequest struct {
	SKU    string `json:"sku"`
	Active *bool  `json:"activo"`
}

// readActiveRequest rejects aliases, duplicate keys, unknown fields or nulls.
func readActiveRequest(r *http.Request) (activeRequest, bool) {
	var v activeRequest
	d := json.NewDecoder(io.LimitReader(r.Body, 513))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return v, false
	}
	seen := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		key, ok := t.(string)
		if err != nil || !ok || seen[key] {
			return v, false
		}
		seen[key] = true
		switch key {
		case "sku":
			if d.Decode(&v.SKU) != nil {
				return v, false
			}
		case "activo":
			if d.Decode(&v.Active) != nil || v.Active == nil {
				return v, false
			}
		default:
			return v, false
		}
	}
	t, err := d.Token()
	if err != nil || t != json.Delim('}') || d.Decode(new(any)) != io.EOF || !ValidSKU(v.SKU) || v.Active == nil {
		return v, false
	}
	return v, true
}
func serveOperations(ctx context.Context, w http.ResponseWriter, r *http.Request, id string, st *store.Store) {
	// A dedicated key and worker identity must both match. Strict path and
	// method allowlist; no proxying through to an operational HTTP router.
	if r.Header.Get(WorkerIdentityHeader) != id || len(r.Header.Values(WorkerIdentityHeader)) != 1 || r.URL.EscapedPath() != r.URL.Path || r.URL.RequestURI() != r.RequestURI || len(r.TransferEncoding) != 0 {
		http.Error(w, "not found", 404)
		return
	}
	if r.URL.Path == ProductActiveEndpoint && r.Method == http.MethodPost && r.URL.RawQuery == "" && !r.URL.ForceQuery {
		if r.ContentLength < 1 || r.ContentLength > 512 || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad request", 400)
			return
		}
		req, ok := readActiveRequest(r)
		if !ok {
			http.Error(w, "bad request", 400)
			return
		}
		err := st.SetWorkerProductActive(ctx, req.SKU, *req.Active)
		operationResponse(w, ProductActiveSnapshot{Worker: id, SKU: req.SKU, Active: *req.Active}, err)
		return
	}
	if r.Method != http.MethodGet || r.ContentLength != 0 {
		http.Error(w, "not found", 404)
		return
	}
	switch r.URL.Path {
	case CatalogEndpoint:
		q, ok := strictQuery(r, "offset")
		n, valid := parseOffset(q.Get("offset"))
		if !ok || !valid {
			http.Error(w, "bad request", 400)
			return
		}
		v, err := catalogPage(ctx, id, st, n)
		operationResponse(w, v, err)
	case ContactsEndpoint:
		q, ok := strictQuery(r, "offset", "archived")
		n, valid := parseOffset(q.Get("offset"))
		a := q.Get("archived")
		if !ok || !valid || (a != "true" && a != "false") {
			http.Error(w, "bad request", 400)
			return
		}
		v, err := contactsPage(ctx, id, st, n, a == "true")
		operationResponse(w, v, err)
	case ConversationEndpoint:
		q, ok := strictQuery(r, "phone", "before")
		before, valid := parseBefore(q.Get("before"))
		phone := q.Get("phone")
		if !ok || !valid || !ValidPhone(phone) {
			http.Error(w, "bad request", 400)
			return
		}
		v, err := conversationPage(ctx, id, st, phone, before)
		operationResponse(w, v, err)
	default:
		http.Error(w, "not found", 404)
	}
}
