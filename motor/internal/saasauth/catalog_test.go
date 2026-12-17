package saasauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestCatalogIsolationAndLifecycle(t *testing.T) {
	ctx := context.Background()
	r, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a, err := r.ResolveGoogleIdentity(ctx, "a", "a@example.test", "A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.ResolveGoogleIdentity(ctx, "b", "b@example.test", "B")
	if err != nil {
		t.Fatal(err)
	}
	w1, err := r.CreateWorkspace(ctx, a.ID, "Vantora", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	w2, err := r.CreateWorkspace(ctx, a.ID, "Studio", "services", "USD")
	if err != nil {
		t.Fatal(err)
	}
	w3, err := r.CreateWorkspace(ctx, b.ID, "Other", "mixed", "COP")
	if err != nil {
		t.Fatal(err)
	}
	secretA, err := r.IssueSession(ctx, a.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	secretB, err := r.IssueSession(ctx, b.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://saas.example.test"
	s, err := New(origin, r, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	req := func(method, path, body, secret, from string, code int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if secret != "" {
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		if from != "" {
			request.Header.Set("Origin", from)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request)
		if w.Code != code {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, code, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return w
	}
	base := func(w tenancy.Workspace) string { return "/api/workspaces/" + w.ID + "/catalog" }
	const product = `{"tipo":"product","nombre":"Pizarra","descripcion":"LED","precio_unidades_menores":6900000,"existencias":10}`
	const service = `{"tipo":"service","nombre":"Diseño","precio_unidades_menores":5000}`
	req("GET", base(w1), "", "", "", 401)
	req("POST", base(w1), product, secretA, "https://wrong.example", 403)
	req("POST", base(w1), service, secretA, origin, 400)
	req("POST", base(w2), product, secretA, origin, 400)
	req("POST", base(w1), `{"tipo":"product","nombre":"X","precio_unidades_menores":-1}`, secretA, origin, 400)
	req("POST", base(w1), `{"tipo":"product","nombre":"X"}`, secretA, origin, 400)
	req("POST", base(w1), `{"tipo":"product","nombre":"X","precio_unidades_menores":0,"workspace_id":"fake"}`, secretA, origin, 400)
	req("POST", base(w2), `{"tipo":"service","nombre":"X","precio_unidades_menores":0,"existencias":0}`, secretA, origin, 400)
	var i, j tenancy.CatalogItem
	if err := json.Unmarshal(req("POST", base(w1), product, secretA, origin, 201).Body.Bytes(), &i); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(req("POST", base(w2), service, secretA, origin, 201).Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	if i.ID == "" || i.Currency != "COP" || i.Stock == nil || *i.Stock != 10 || j.Currency != "USD" || j.Stock != nil {
		t.Fatalf("incorrect items: %+v %+v", i, j)
	}
	if got := req("GET", base(w1), "", secretA, "", 200).Body.String(); strings.Contains(got, j.ID) || !strings.Contains(got, i.ID) {
		t.Fatal("catalog mixed")
	}
	req("GET", base(w1), "", secretB, "", 404)
	req("GET", base(w2)+"/"+i.ID, "", secretA, "", 404)
	req("GET", base(w3)+"/"+i.ID, "", secretB, "", 404)
	req("PUT", base(w2)+"/"+i.ID, service, secretA, origin, 404)
	req("DELETE", base(w1)+"/"+i.ID, "", secretB, origin, 404)
	req("PUT", base(w1)+"/"+i.ID, strings.Replace(product, "Pizarra", "Pizarra 2", 1), secretA, origin, 200)
	req("GET", base(w1)+"?limit=101", "", secretA, "", 400)
	req("DELETE", base(w1)+"/"+i.ID, "", secretA, origin, 204)
	req("DELETE", base(w1)+"/"+i.ID, "", secretA, origin, 204)
	if got := req("GET", base(w1), "", secretA, "", 200).Body.String(); strings.TrimSpace(got) != "[]" {
		t.Fatal("archived item still listed")
	}
	req("PUT", base(w1)+"/"+i.ID, product, secretA, origin, 404)
	var archived tenancy.CatalogItem
	if err := json.Unmarshal(req("GET", base(w1)+"/"+i.ID, "", secretA, "", 200).Body.Bytes(), &archived); err != nil || archived.ArchivedAt == nil {
		t.Fatal("archive not retained")
	}
	req("DELETE", "/auth/session", "", secretA, origin, 204)
	req("GET", base(w1), "", secretA, "", 401)
}
