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

func TestWhatsAppRegistryAPI(t *testing.T) {
	ctx := context.Background()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	user := func(subject string) (tenancy.User, string) {
		t.Helper()
		u, err := reg.ResolveGoogleIdentity(ctx, subject, subject+"@example.test", subject)
		if err != nil {
			t.Fatal(err)
		}
		secret, err := reg.IssueSession(ctx, u.ID, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return u, secret
	}
	a, sa := user("a")
	b, sb := user("b")
	ws := func(u tenancy.User, name string) tenancy.Workspace {
		t.Helper()
		w, err := reg.CreateWorkspace(ctx, u.ID, name, "mixed", "COP")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	w1, w2, w3 := ws(a, "Uno"), ws(a, "Dos"), ws(b, "Tres")
	const origin = "https://saas.example.test"
	server, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	h := server.Handler()
	req := func(method, path, body, secret, from string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if secret != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		if from != "" {
			r.Header.Set("Origin", from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response cacheable")
		}
		return w
	}
	base := func(w tenancy.Workspace) string { return "/api/workspaces/" + w.ID + "/whatsapp-connections" }
	const c1 = `{"nombre":"Ventas demo","telefono":"+12025550101","canal":"cloud_api"}`
	const c2 = `{"nombre":"Soporte demo","telefono":"+12025550102","canal":"web"}`
	const c3 = `{"nombre":"Otro negocio","telefono":"+12025550103","canal":"cloud_api"}`
	req("GET", base(w1), "", "", "", 401)
	req("POST", base(w1), c1, sa, "https://foreign.example", 403)
	req("POST", base(w1), c1, sa, "", 403)
	req("POST", base(w1), strings.Replace(c1, "}", `,"estado":"connected"}`, 1), sa, origin, 400)
	req("POST", base(w1), strings.Replace(c1, "}", `,"token":"ficticio"}`, 1), sa, origin, 400)
	req("POST", base(w1), strings.Replace(c1, "cloud_api", "other", 1), sa, origin, 400)
	req("POST", base(w1), strings.Replace(c1, "+12025550101", "2025550101", 1), sa, origin, 400)
	create := func(w tenancy.Workspace, secret, body string) tenancy.WhatsAppConnection {
		t.Helper()
		var c tenancy.WhatsAppConnection
		if err := json.Unmarshal(req("POST", base(w), body, secret, origin, 201).Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if c.ID == "" || c.Status != "pending" {
			t.Fatalf("unexpected connection: %+v", c)
		}
		return c
	}
	one := create(w1, sa, c1)
	two := create(w1, sa, c2)
	three := create(w2, sa, c3)
	req("POST", base(w1), c1, sa, origin, 409)
	otherPending := create(w3, sb, c1)
	if otherPending.ID == one.ID {
		t.Fatal("pending entries shared connection identity")
	}
	conflict := req("POST", base(w3), c1, sb, origin, 409).Body.String()
	if strings.Contains(conflict, one.ID) || strings.Contains(conflict, w1.ID) || strings.Contains(conflict, "Ventas demo") {
		t.Fatal("conflict leaked ownership")
	}
	req("GET", base(w1), "", sb, "", 404)
	req("GET", base(w2)+"/"+one.ID, "", sa, "", 404)
	req("PUT", base(w2)+"/"+one.ID, c1, sa, origin, 404)
	req("DELETE", base(w1)+"/"+one.ID, "", sb, origin, 404)
	req("GET", base(w1)+"?limit=0", "", sa, "", 400)
	w := req("GET", base(w1), "", sa, "", 200)
	var entries []tenancy.WhatsAppConnection
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil || len(entries) != 2 || strings.Contains(w.Body.String(), three.ID) {
		t.Fatal("connection list mixed business", err)
	}
	req("PUT", base(w1)+"/"+one.ID, strings.Replace(c1, "+12025550101", "+12025550104", 1), sa, origin, 400)
	req("PUT", base(w1)+"/"+one.ID, strings.Replace(c1, "cloud_api", "web", 1), sa, origin, 400)
	edited := req("PUT", base(w1)+"/"+one.ID, strings.Replace(c1, "Ventas demo", "Ventas actualizadas", 1), sa, origin, 200)
	if !strings.Contains(edited.Body.String(), "Ventas actualizadas") {
		t.Fatal("name not updated")
	}
	req("DELETE", base(w1)+"/"+one.ID, "", sa, origin, 204)
	req("DELETE", base(w1)+"/"+one.ID, "", sa, origin, 204)
	disabled := req("GET", base(w1)+"/"+one.ID, "", sa, "", 200)
	if !strings.Contains(disabled.Body.String(), `"estado":"disabled"`) {
		t.Fatal("not disabled")
	}
	wantOther := req("GET", base(w1)+"/"+two.ID, "", sa, "", 200)
	if !strings.Contains(wantOther.Body.String(), `"estado":"pending"`) {
		t.Fatal("other number changed")
	}
	req("POST", base(w1), c1, sa, origin, 409)
	req("DELETE", "/auth/session", "", sa, origin, 204)
	req("GET", base(w1), "", sa, "", 401)
}
