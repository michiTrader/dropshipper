package api

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/dropkiller"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

type chatProduct struct {
	SKU   string `json:"sku"`
	Name  string `json:"nombre"`
	Image string `json:"imagen"`
}

type contactView struct {
	store.Contact
	Product *chatProduct `json:"producto_contexto,omitempty"`
}

func (s *Server) contactView(ctx context.Context, c store.Contact) contactView {
	v := contactView{Contact: c}
	if s.Engine == nil {
		return v
	}
	if resolver, ok := s.Engine.Agent.(interface {
		ConversationProduct(context.Context, string) (catalog.Product, error)
	}); ok {
		if p, err := resolver.ConversationProduct(ctx, c.Phone); err == nil && p.SKU != "" {
			v.Product = &chatProduct{SKU: p.SKU, Name: p.Name, Image: "/api/avatar-producto/" + url.PathEscape(p.SKU)}
		}
	}
	return v
}

type avatarEntry struct {
	mu    sync.Mutex
	url   string
	until time.Time
}

// Uploaded product photos take precedence; then saved catalog images, then
// the supplier's exact product. The request never needs the customer's photo.
func (s *Server) chatProductAvatar(w http.ResponseWriter, r *http.Request) {
	p, ok := s.Catalog.Get(r.PathValue("sku"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	if photos, err := s.Store.ProductMediaList(ctx, p.SKU); err == nil {
		for _, m := range photos {
			if !m.Active || !strings.HasPrefix(m.MIME, "image/") {
				continue
			}
			if _, data, err := s.Store.ReadProductMedia(ctx, p.SKU, m.ID); err == nil {
				w.Header().Set("Content-Type", m.MIME)
				w.Header().Set("Cache-Control", "private, max-age=60")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				http.ServeContent(w, r, m.Name, time.Time{}, bytes.NewReader(data))
				return
			}
		}
	}
	if image, err := s.Store.CandidateProductImage(ctx, p.SKU, p.DropiProductID); err == nil {
		if image = dropkiller.PublicImageURL(image); image != "" {
			redirectAvatar(w, r, image)
			return
		}
	}
	if p.DropiProductID == "" || s.Hub == nil {
		http.NotFound(w, r)
		return
	}
	value, _ := s.chatAvatars.LoadOrStore(p.SKU+"/"+p.DropiProductID, &avatarEntry{})
	entry := value.(*avatarEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if !time.Now().Before(entry.until) {
		entry.url = ""
		entry.until = time.Now().Add(time.Minute)
		if client := s.Hub.Dropi(); client != nil {
			lookup, cancel := context.WithTimeout(ctx, 6*time.Second)
			product, err := client.Product(lookup, p.DropiProductID)
			cancel()
			if err == nil {
				entry.url = dropkiller.PublicImageURL(product.Image)
			}
			if entry.url != "" {
				entry.until = time.Now().Add(30 * time.Minute)
			}
		}
	}
	if entry.url == "" {
		w.Header().Set("Cache-Control", "private, max-age=30")
		http.NotFound(w, r)
		return
	}
	redirectAvatar(w, r, entry.url)
}

func redirectAvatar(w http.ResponseWriter, r *http.Request, image string) {
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, image, http.StatusFound)
}
