package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestChatAvatarTracksProductContextAndReset(t *testing.T) {
	e := newEnv(t, "")
	ctx := t.Context()
	for _, p := range []catalog.Product{
		{SKU: "HELI", Name: "Helicóptero inteligente", Active: true, Offers: []catalog.Offer{{ID: "x1", Units: 1, Price: 59900}}},
		{SKU: "LED", Name: "Pizarra LED", Active: true, Offers: []catalog.Offer{{ID: "x1", Units: 1, Price: 69000}}},
	} {
		if _, err := e.cat.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	const phone = "573009999999"
	if _, err := e.srv.Store.EnsureContact(ctx, phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	write := func(direction, sender, body, adSKU string) {
		t.Helper()
		if _, err := e.srv.Store.AddMessage(ctx, store.Message{Phone: phone, Direction: direction, Sender: sender, Body: body, AdSKU: adSKU}); err != nil {
			t.Fatal(err)
		}
	}
	current := func(want string) {
		t.Helper()
		var out struct {
			Contact contactView `json:"contacto"`
		}
		r := e.do("GET", "/api/contactos/"+phone, nil)
		if r.Code != 200 || json.Unmarshal([]byte(r.Body), &out) != nil {
			t.Fatalf("respuesta: %+v", r)
		}
		if want == "" {
			if out.Contact.Product != nil {
				t.Fatalf("producto inesperado: %+v", out.Contact.Product)
			}
			return
		}
		if out.Contact.Product == nil || out.Contact.Product.SKU != want || !strings.HasSuffix(out.Contact.Product.Image, "/"+want) {
			t.Fatalf("contexto esperado %s: %+v", want, out.Contact.Product)
		}
	}
	write(store.DirIn, store.SenderCustomer, "Precio?", "")
	write(store.DirOut, store.SenderAI, "¿Te interesa el helicóptero?", "")
	current("") // never identify from an AI guess
	write(store.DirIn, store.SenderCustomer, "Hola, quiero información", "HELI")
	current("HELI")
	write(store.DirIn, store.SenderCustomer, "Me interesa la pizarra LED", "")
	current("LED")
	var page []contactView
	r := e.do("GET", "/api/contactos?limite=50", nil)
	if err := json.Unmarshal([]byte(r.Body), &page); err != nil || len(page) != 1 || page[0].Product == nil || page[0].Product.SKU != "LED" {
		t.Fatalf("lista: %s", r.Body)
	}
	if _, err := e.srv.Store.ResetChatContext(ctx, phone); err != nil {
		t.Fatal(err)
	}
	current("")
	photo := []byte("product photo fixture")
	if err := e.srv.Store.AddProductMedia(ctx, "LED", store.ProductMedia{Name: "pizarra.png", MIME: "image/png", Active: true}, photo); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/avatar-producto/LED", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != string(photo) {
		t.Fatalf("foto: %d %s", w.Code, w.Body.String())
	}
}
