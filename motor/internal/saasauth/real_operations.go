package saasauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// Only fixed, typed operations. The caller cannot select a socket, key or URL.
type RealMotorOperations struct {
	Catalog      func(context.Context, int) (realworker.CatalogSnapshot, error)
	Contacts     func(context.Context, int, bool) (realworker.ContactsSnapshot, error)
	Conversation func(context.Context, string, int64) (realworker.ConversationSnapshot, error)
	SetActive    func(context.Context, string, bool) (realworker.ProductActiveSnapshot, error)
}

func (s *Server) ConfigureRealMotorOperations(ops map[string]RealMotorOperations) error {
	m := make(map[string]RealMotorOperations, len(ops))
	for id, o := range ops {
		if len(id) != 43 || !realworker.ValidID(id) || o.Catalog == nil || o.Contacts == nil || o.Conversation == nil || o.SetActive == nil {
			return errors.New("operaciones de Motor inválidas")
		}
		m[id] = o
	}
	s.realMotorOperations = m
	return nil
}
func (s *Server) realOperation(w http.ResponseWriter, r *http.Request, call func(context.Context, string, RealMotorOperations) (any, error)) {
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	workspace := r.PathValue("id")
	id, err := s.registry.RealMotorForOwner(r.Context(), u.ID, workspace)
	if errors.Is(err, tenancy.ErrNotFound) {
		fail(w, 404, "negocio no encontrado")
		return
	}
	if err != nil {
		fail(w, 500, "no se pudo consultar el Motor")
		return
	}
	if s.legacyFor(r.Context(), u.ID, workspace) {
		fail(w, 409, "abre el Motor existente")
		return
	}
	if id == "" {
		fail(w, 409, "Motor no asignado")
		return
	}
	o, ok := s.realMotorOperations[id]
	if !ok {
		fail(w, 503, "Motor aislado no disponible")
		return
	}
	v, err := call(r.Context(), id, o)
	if errors.Is(err, errRealInput) {
		fail(w, 400, "solicitud inválida")
		return
	}
	if errors.Is(err, realworker.ErrWorkerNotFound) {
		fail(w, 404, "registro no encontrado")
		return
	}
	if err != nil || r.Context().Err() != nil {
		fail(w, 503, "Motor aislado no disponible")
		return
	}
	sendJSON(w, 200, v)
}

var errRealInput = errors.New("invalid input")

func realQuery(r *http.Request, keys ...string) (url.Values, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != len(keys) {
		return nil, false
	}
	for _, k := range keys {
		if len(q[k]) != 1 {
			return nil, false
		}
	}
	return q, true
}
func realOffset(q url.Values) (int, bool) {
	n, e := strconv.Atoi(q.Get("offset"))
	return n, e == nil && realworker.ValidOffset(n) && strconv.Itoa(n) == q.Get("offset")
}
func (s *Server) realCatalog(w http.ResponseWriter, r *http.Request) {
	s.realOperation(w, r, func(ctx context.Context, id string, o RealMotorOperations) (any, error) {
		q, ok := realQuery(r, "offset")
		n, valid := realOffset(q)
		if !ok || !valid {
			return nil, errRealInput
		}
		v, e := o.Catalog(ctx, n)
		if e != nil {
			return nil, e
		}
		if v.Worker != id || len(v.Products) > realworker.PageSize {
			return nil, errors.New("invalid worker result")
		}
		return map[string]any{"productos": v.Products, "mas": v.More}, nil
	})
}
func (s *Server) realContacts(w http.ResponseWriter, r *http.Request) {
	s.realOperation(w, r, func(ctx context.Context, id string, o RealMotorOperations) (any, error) {
		q, ok := realQuery(r, "offset", "archived")
		n, valid := realOffset(q)
		a := q.Get("archived")
		if !ok || !valid || (a != "true" && a != "false") {
			return nil, errRealInput
		}
		v, e := o.Contacts(ctx, n, a == "true")
		if e != nil {
			return nil, e
		}
		if v.Worker != id || len(v.Contacts) > realworker.PageSize {
			return nil, errors.New("invalid worker result")
		}
		return map[string]any{"contactos": v.Contacts, "mas": v.More}, nil
	})
}
func (s *Server) realConversation(w http.ResponseWriter, r *http.Request) {
	s.realOperation(w, r, func(ctx context.Context, id string, o RealMotorOperations) (any, error) {
		q, ok := realQuery(r, "before")
		b, e := strconv.ParseInt(q.Get("before"), 10, 64)
		phone := r.PathValue("contact")
		if !ok || e != nil || b < 0 || strconv.FormatInt(b, 10) != q.Get("before") || !realworker.ValidPhone(phone) {
			return nil, errRealInput
		}
		v, e := o.Conversation(ctx, phone, b)
		if e != nil {
			return nil, e
		}
		if v.Worker != id || v.Contact.Phone != phone || len(v.Messages) > realworker.PageSize {
			return nil, errors.New("invalid worker result")
		}
		return map[string]any{"contacto": v.Contact, "mensajes": v.Messages, "mas": v.More}, nil
	})
}
func (s *Server) realProductActive(w http.ResponseWriter, r *http.Request) {
	s.realOperation(w, r, func(ctx context.Context, id string, o RealMotorOperations) (any, error) {
		sku := r.PathValue("sku")
		if r.URL.RawQuery != "" || !realworker.ValidSKU(sku) || r.ContentLength < 1 || r.ContentLength > 128 || r.Header.Get("Content-Type") != "application/json" {
			return nil, errRealInput
		}
		d := json.NewDecoder(io.LimitReader(r.Body, 129))
		t, e := d.Token()
		if e != nil || t != json.Delim('{') {
			return nil, errRealInput
		}
		t, e = d.Token()
		if e != nil || t != "activo" {
			return nil, errRealInput
		}
		var active *bool
		if d.Decode(&active) != nil || active == nil {
			return nil, errRealInput
		}
		t, e = d.Token()
		if e != nil || t != json.Delim('}') || d.Decode(new(any)) != io.EOF {
			return nil, errRealInput
		}
		v, e := o.SetActive(ctx, sku, *active)
		if e != nil {
			return nil, e
		}
		if v.Worker != id || v.SKU != sku || v.Active != *active {
			return nil, errors.New("invalid worker result")
		}
		return map[string]any{"sku": sku, "activo": v.Active}, nil
	})
}
