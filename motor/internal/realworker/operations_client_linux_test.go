//go:build linux

package realworker

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r.RequestURI = r.URL.RequestURI()
	if r.Host == "" {
		r.Host = r.URL.Host
	}
	w := httptest.NewRecorder()
	t.h.ServeHTTP(w, r)
	return w.Result(), nil
}
func TestRealWorkerClientContract(t *testing.T) {
	ctx := t.Context()
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer st.Close()
	if e = st.SaveProductRow(ctx, store.ProductRow{SKU: "test", Data: `{"nombre":"Test"}`, Active: true}); e != nil {
		t.Fatal(e)
	}
	key := strings.Repeat("ab", 32)
	h, e := NewStoreHandler("alpha", key, st)
	if e != nil {
		t.Fatal(e)
	}
	client := &http.Client{Transport: handlerTransport{h}}
	read := func(id string, c *http.Client) (CatalogSnapshot, error) {
		return requestOperation(ctx, c, id, key, "GET", CatalogEndpoint, url.Values{"offset": {"0"}}, nil, func(v CatalogSnapshot) string { return v.Worker })
	}
	v, e := read("alpha", client)
	if e != nil || len(v.Products) != 1 || v.Products[0].SKU != "test" {
		t.Fatal(v, e)
	}
	if _, e = read("beta", client); e == nil {
		t.Fatal("wrong worker accepted")
	}
	bad := &http.Client{Transport: handlerTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(CatalogSnapshot{Worker: "beta"})
	})}}
	if _, e = read("alpha", bad); e == nil {
		t.Fatal("wrong response identity accepted")
	}
	bad.Transport = handlerTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"worker":"alpha","productos":[],"mas":false,"secret":"bad"}`))
	})}
	if _, e = read("alpha", bad); e == nil {
		t.Fatal("unexpected fields accepted")
	}
}
