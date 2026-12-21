package realworker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestRealWorkerOperationsIsolation(t *testing.T) {
	ctx := t.Context()
	create := func(id, key, label string) (*store.Store, http.Handler) {
		st, e := store.Open(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { st.Close() })
		for i := 0; i < 52; i++ {
			sku := fmt.Sprintf("sku-%02d", i)
			if e := st.SaveProductRow(ctx, store.ProductRow{SKU: sku, Data: fmt.Sprintf(`{"nombre":%q,"ofertas":[{"unidades":1,"precio":12345}]}`, label+sku), Active: true, Position: i}); e != nil {
				t.Fatal(e)
			}
		}
		if _, e := st.EnsureContact(ctx, "555", label, false); e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 52; i++ {
			if _, e := st.AddMessage(ctx, store.Message{Phone: "555", Direction: "in", Kind: "text", Body: fmt.Sprintf("%s-%d", label, i)}); e != nil {
				t.Fatal(e)
			}
		}
		h, e := NewStoreHandler(id, key, st)
		if e != nil {
			t.Fatal(e)
		}
		return st, h
	}
	ka, kb := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	a, ha := create("alpha", ka, "Alpha")
	b, hb := create("beta", kb, "Beta")
	call := func(h http.Handler, id, key, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = Host
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set(WorkerIdentityHeader, id)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d: %s", path, w.Code, w.Body.String())
		}
		return w
	}
	p := CatalogEndpoint + "?offset=0"
	var page CatalogSnapshot
	w := call(ha, "alpha", ka, "GET", p, "", 200)
	if e := json.Unmarshal(w.Body.Bytes(), &page); e != nil || len(page.Products) != 50 || !page.More || page.Products[0].Price != 12345 || !strings.HasPrefix(page.Products[0].Name, "Alpha") {
		t.Fatalf("catalog: %+v %v", page, e)
	}
	if strings.Contains(w.Body.String(), "Beta") {
		t.Fatal("cross-store data")
	}
	w = call(hb, "beta", kb, "GET", p, "", 200)
	if strings.Contains(w.Body.String(), "Alpha") {
		t.Fatal("cross-store data")
	}
	call(hb, "alpha", ka, "GET", p, "", 401)
	call(hb, "alpha", kb, "GET", p, "", 404)
	call(ha, "alpha", ka, "GET", p+"&offset=1", "", 400)
	w = call(ha, "alpha", ka, "GET", ConversationEndpoint+"?phone=555&before=0", "", 200)
	var chat ConversationSnapshot
	if e := json.Unmarshal(w.Body.Bytes(), &chat); e != nil || len(chat.Messages) != 50 || !chat.More || chat.Messages[0].Text != "Alpha-2" {
		t.Fatalf("conversation: %+v %v", chat, e)
	}
	w = call(ha, "alpha", ka, "GET", fmt.Sprintf("%s?phone=555&before=%d", ConversationEndpoint, chat.Messages[0].ID), "", 200)
	if e := json.Unmarshal(w.Body.Bytes(), &chat); e != nil || len(chat.Messages) != 2 || chat.More {
		t.Fatal("incorrect pagination", e)
	}
	call(ha, "alpha", ka, "GET", ContactsEndpoint+"?archived=false&offset=0", "", 200)
	call(ha, "alpha", ka, "POST", ProductActiveEndpoint, `{"sku":"sku-00","activo":false}`, 200)
	call(ha, "alpha", ka, "POST", ProductActiveEndpoint, `{"sku":"sku-00","activo":true,"activo":false}`, 400)
	ar, e := a.WorkerProductPage(ctx, 0, 1)
	if e != nil || ar[0].Active {
		t.Fatal("activation not persisted", e)
	}
	br, e := b.WorkerProductPage(ctx, 0, 1)
	if e != nil || !br[0].Active {
		t.Fatal("cross-store mutation", e)
	}
}
