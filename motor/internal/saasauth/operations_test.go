package saasauth

import (
	"context"
	"encoding/json"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCustomerAndDraftOrderIsolation(t *testing.T) {
	ctx := context.Background()
	r, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	user := func(subject string) (tenancy.User, string) {
		t.Helper()
		u, e := r.ResolveGoogleIdentity(ctx, subject, subject+"@example.test", subject)
		if e != nil {
			t.Fatal(e)
		}
		secret, e := r.IssueSession(ctx, u.ID, time.Hour)
		if e != nil {
			t.Fatal(e)
		}
		return u, secret
	}
	a, sa := user("a")
	b, sb := user("b")
	workspace := func(u tenancy.User, name string) tenancy.Workspace {
		t.Helper()
		w, e := r.CreateWorkspace(ctx, u.ID, name, "mixed", "COP")
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	w1, w2, w3 := workspace(a, "Vantora"), workspace(a, "Studio"), workspace(b, "Other")
	item := func(u tenancy.User, w tenancy.Workspace, name string) tenancy.CatalogItem {
		t.Helper()
		p := int64(6900000)
		stock := int64(10)
		i, e := r.SaveCatalog(ctx, u.ID, w.ID, "", tenancy.CatalogInput{Kind: "product", Name: name, PriceMinor: &p, Stock: &stock})
		if e != nil {
			t.Fatal(e)
		}
		return i
	}
	i1, i2 := item(a, w1, "Pizarra"), item(a, w2, "Otro")
	const origin = "https://saas.example.test"
	s, e := New(origin, r, &mockProvider{})
	if e != nil {
		t.Fatal(e)
	}
	h := s.Handler()
	req := func(method, path, body, secret, from string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if secret != "" {
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		if from != "" {
			request.Header.Set("Origin", from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request)
		if w.Code != want {
			t.Fatalf("%s %s returned %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return w
	}
	base := func(w tenancy.Workspace) string { return "/api/workspaces/" + w.ID }
	create := func(w tenancy.Workspace, secret string) tenancy.Customer {
		t.Helper()
		var c tenancy.Customer
		if e := json.Unmarshal(req("POST", base(w)+"/customers", `{"nombre":"Cliente ficticio","correo":"cliente@example.test","telefono":"+573001112233"}`, secret, origin, 201).Body.Bytes(), &c); e != nil {
			t.Fatal(e)
		}
		return c
	}
	c1, c2 := create(w1, sa), create(w2, sa)
	req("GET", base(w1)+"/customers", "", sb, "", 404)
	req("GET", base(w1)+"/customers", "", "", "", 401)
	req("GET", base(w2)+"/customers/"+c1.ID, "", sa, "", 404)
	req("DELETE", base(w1)+"/customers/"+c1.ID, "", sb, origin, 404)
	req("POST", base(w1)+"/customers", `{"nombre":"X","telefono":"300 111 2233"}`, sa, origin, 400)
	req("POST", base(w1)+"/customers", `{"nombre":"X","correo":"No <x@example.test>"}`, sa, origin, 400)
	req("POST", base(w1)+"/customers", `{"nombre":"X"}`, sa, "https://foreign.example", 403)
	if got := req("GET", base(w1)+"/customers", "", sa, "", 200).Body.String(); !strings.Contains(got, c1.ID) || strings.Contains(got, c2.ID) {
		t.Fatal("customer list crossed workspace")
	}
	body := func(key, cid, iid string, n int64) string {
		raw, e := json.Marshal(tenancy.DraftOrderInput{RequestKey: key, CustomerID: cid, Lines: []tenancy.DraftLineInput{{ItemID: iid, Quantity: n}}})
		if e != nil {
			t.Fatal(e)
		}
		return string(raw)
	}
	const key = "draft-request-000001"
	orders := base(w1) + "/orders"
	req("POST", orders, body(key, c2.ID, i1.ID, 2), sa, origin, 404)
	req("POST", orders, body(key, c1.ID, i2.ID, 2), sa, origin, 404)
	req("POST", orders, body(key, c1.ID, i1.ID, 0), sa, origin, 400)
	req("POST", orders, strings.Replace(body(key, c1.ID, i1.ID, 2), "{", `{"total_unidades_menores":1,`, 1), sa, origin, 400)
	if got := req("GET", orders, "", sa, "", 200).Body.String(); strings.TrimSpace(got) != "[]" {
		t.Fatal("invalid draft persisted")
	}
	var o tenancy.DraftOrderDetail
	if e := json.Unmarshal(req("POST", orders, body(key, c1.ID, i1.ID, 2), sa, origin, 201).Body.Bytes(), &o); e != nil {
		t.Fatal(e)
	}
	if o.Status != "draft" || o.TotalMinor != 13800000 || o.Currency != "COP" || len(o.Lines) != 1 || o.Lines[0].UnitPriceMinor != 6900000 {
		t.Fatalf("incorrect draft: %+v", o)
	}
	req("POST", orders, body(key, c1.ID, i1.ID, 3), sa, origin, 409)
	req("GET", orders+"/"+o.ID, "", sb, "", 404)
	req("GET", base(w2)+"/orders/"+o.ID, "", sa, "", 404)
	req("GET", base(w3)+"/orders/"+o.ID, "", sb, "", 404)
	req("DELETE", orders+"/"+o.ID, "", sa, origin, 405)
	price := int64(9900000)
	stock := int64(10)
	if _, err = r.SaveCatalog(ctx, a.ID, w1.ID, i1.ID, tenancy.CatalogInput{Kind: "product", Name: "Pizarra nueva", PriceMinor: &price, Stock: &stock}); err != nil {
		t.Fatal(err)
	}
	req("DELETE", base(w1)+"/customers/"+c1.ID, "", sa, origin, 204)
	var replay tenancy.DraftOrderDetail
	if e := json.Unmarshal(req("POST", orders, body(key, c1.ID, i1.ID, 2), sa, origin, 201).Body.Bytes(), &replay); e != nil {
		t.Fatal(e)
	}
	if replay.ID != o.ID || replay.TotalMinor != o.TotalMinor || replay.Lines[0].Name != "Pizarra" {
		t.Fatal("retry changed snapshot or duplicated draft")
	}
	req("POST", orders, body("draft-request-000002", c1.ID, i1.ID, 2), sa, origin, 404)
	var saved []tenancy.DraftOrder
	if e := json.Unmarshal(req("GET", orders, "", sa, "", 200).Body.Bytes(), &saved); e != nil || len(saved) != 1 {
		t.Fatal("duplicate draft")
	}
	if got, err := r.GetCatalog(ctx, a.ID, w1.ID, i1.ID); err != nil || got.Stock == nil || *got.Stock != 10 {
		t.Fatal("draft should not reserve stock")
	}
	req("GET", base(w2)+"/orders", "", sa, "", 200)
}
