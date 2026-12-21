package saasauth

import (
	"context"
	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrivateLegacyBridgeSelection(t *testing.T) {
	ctx := t.Context()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	const origin = "https://pilot.example.test"
	key := strings.Repeat("b", 64)
	s, err := NewPilot(ctx, origin, reg, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	a, err := reg.CreateWorkspace(ctx, s.pilot.owner.ID, "Vantora", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	b, err := reg.CreateWorkspace(ctx, s.pilot.owner.ID, "Other", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := reg.ResolveGoogleIdentity(ctx, "foreign", "foreign@example.test", "Foreign")
	if err != nil {
		t.Fatal(err)
	}
	c, err := reg.CreateWorkspace(ctx, foreign.ID, "Foreign", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	if s.ConfigurePrivateLegacyBridge(ctx, c.ID, key) == nil {
		t.Fatal("foreign binding accepted")
	}
	g, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if g.ConfigurePrivateLegacyBridge(ctx, a.ID, key) == nil {
		t.Fatal("Google bridge accepted")
	}
	if err = s.ConfigurePrivateLegacyBridge(ctx, a.ID, key); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.legacy.open = func(context.Context) (*http.Cookie, error) {
		calls++
		return &http.Cookie{Name: pilotbridge.CookieName, Value: "opaque", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: time.Now().Add(time.Hour), MaxAge: 3600}, nil
	}
	own, err := reg.IssueSession(ctx, s.pilot.owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.IssueSession(ctx, foreign.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, session, from string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, nil)
		r.Header.Set("Origin", from)
		if session != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	base := "/api/workspaces/" + a.ID + "/motor/"
	if w := request("GET", base+"overview", own, origin); w.Code != 200 || !strings.Contains(w.Body.String(), "motor_real") {
		t.Fatal("real binding absent", w.Code, w.Body)
	}
	if w := request("GET", "/api/workspaces/"+b.ID+"/motor/overview", own, origin); w.Code != 200 || !strings.Contains(w.Body.String(), "sin_asignar") {
		t.Fatal("wrong workspace", w.Body)
	}
	for _, w := range []*httptest.ResponseRecorder{
		request("POST", base+"open", "", origin),
		request("POST", base+"open", other, origin),
		request("POST", base+"open", own, "https://evil.example.test"),
		request("POST", "/api/workspaces/"+b.ID+"/motor/open", own, origin),
		request("POST", base+"open?anything=1", own, origin),
	} {
		if w.Code < 400 || len(w.Result().Cookies()) != 0 {
			t.Fatal("unauthorized session", w.Code)
		}
	}
	if calls != 0 {
		t.Fatal("unauthorized bridge call")
	}
	w := request("POST", base+"open", own, origin)
	if w.Code != 204 || calls != 1 || len(w.Result().Cookies()) != 1 || !validLegacyCookie(w.Result().Cookies()[0]) {
		t.Fatal("bridge failed", w.Code)
	}
	w = request("DELETE", "/auth/session", own, origin)
	if w.Code != 204 {
		t.Fatal("logout failed", w.Code)
	}
	revoked := false
	for _, c := range w.Result().Cookies() {
		if c.Name == pilotbridge.CookieName && c.MaxAge < 0 {
			revoked = true
		}
	}
	if !revoked {
		t.Fatal("Motor session not cleared")
	}
}
