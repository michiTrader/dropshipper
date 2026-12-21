package saasauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestScopedMotorPanel(t *testing.T) {
	ctx := t.Context()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	owner, err := reg.ResolveGoogleIdentity(ctx, "panel-a", "a@example.test", "A")
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.ResolveGoogleIdentity(ctx, "panel-b", "b@example.test", "B")
	if err != nil {
		t.Fatal(err)
	}
	readers := map[string]TestMotorReader{}
	panels := map[string]TestPanelReader{}
	makeWorkspace := func(name string) (tenancy.Workspace, string) {
		t.Helper()
		w, e := reg.CreateWorkspace(ctx, owner.ID, name, "products", "COP")
		if e != nil {
			t.Fatal(e)
		}
		id, e := reg.ReserveTestMotor(ctx, w.ID)
		if e != nil {
			t.Fatal(e)
		}
		st, e := store.Open(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { st.Close() })
		if e = st.SaveProductRow(ctx, store.ProductRow{SKU: "same", Data: `{"nombre":"` + name + `"}`, Active: true}); e != nil {
			t.Fatal(e)
		}
		readers[id] = st.ReadTestMotorOverview
		panels[id] = st.ReadTestMotorPanel
		return w, id
	}
	a, idA := makeWorkspace("Alpha panel")
	b, _ := makeWorkspace("Beta panel")
	empty, err := reg.CreateWorkspace(ctx, owner.ID, "Empty", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	token, err := reg.IssueSession(ctx, owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := reg.IssueSession(ctx, other.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://saas.example.test"
	s, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureTestMotorReaders(readers); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureTestPanelReaders(panels); err != nil {
		t.Fatal(err)
	}
	delete(panels, idA) // registered reader map is immutable
	h := s.Handler()
	base := func(w tenancy.Workspace) string { return "/saas/motor/" + w.ID + "/" }
	req := func(method, path, secret string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, nil)
		r.Header.Set("Origin", origin)
		if secret != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != status {
			t.Fatalf("%s: %d want %d: %s", path, out.Code, status, out.Body)
		}
		if out.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache enabled")
		}
		return out
	}
	for _, suffix := range []string{"", "data", "panel.js", "panel.css", "styles.css", "fonts/barlow-latin-400-normal.woff2", "icon.svg"} {
		req("GET", base(a)+suffix, "", 401)
		req("GET", base(a)+suffix, otherToken, 404)
		req("GET", base(a)+suffix, token, 200)
	}
	html := req("GET", base(a), token, 200)
	if strings.Contains(html.Body.String(), "src=\"/") || !strings.Contains(html.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("page not scoped")
	}
	if css := req("GET", base(a)+"styles.css", token, 200).Body.String(); strings.Contains(css, "url(/fonts/") {
		t.Fatal("global font route")
	}
	req("GET", base(empty), token, 404)
	req("GET", base(a)+"data?worker=other", token, 400)
	req("GET", base(a)+"service-worker.js", token, 404)
	req("GET", base(a)+"api/ajustes", token, 404)
	req("POST", base(a)+"data", token, 405)
	for _, pair := range []struct {
		w    tenancy.Workspace
		name string
	}{{a, "Alpha panel"}, {b, "Beta panel"}, {a, "Alpha panel"}} {
		var data struct {
			Name  string               `json:"negocio"`
			Panel store.TestMotorPanel `json:"panel"`
		}
		if err = json.Unmarshal(req("GET", base(pair.w)+"data", token, 200).Body.Bytes(), &data); err != nil || data.Name != pair.name || len(data.Panel.Products) != 1 || data.Panel.Products[0].Name != pair.name {
			t.Fatal("wrong business", err)
		}
	}
	if err = reg.RevokeSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	req("GET", base(a)+"data", token, 401)
}
