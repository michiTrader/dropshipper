package saasauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestPilotAccessAndRotation(t *testing.T) {
	ctx := context.Background()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	const origin = "https://saas.example.test"
	key := strings.Repeat("0123456789abcdef", 4)
	digest := func(s string) string { a := sha256.Sum256([]byte(s)); return hex.EncodeToString(a[:]) }
	if _, err := NewPilot(ctx, origin, reg, "weak"); err == nil {
		t.Fatal("invalid digest accepted")
	}
	pilot, err := NewPilot(ctx, origin, reg, digest(key))
	if err != nil {
		t.Fatal(err)
	}
	googleUser, err := reg.ResolveGoogleIdentity(ctx, "google-test", "demo@example.test", "Google user")
	if err != nil {
		t.Fatal(err)
	}
	gs, err := reg.IssueSession(ctx, googleUser.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	googleCookie := &http.Cookie{Name: sessionCookie, Value: gs}
	g, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	req := func(s *Server, method, path, body, from string, c *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if from != "" {
			r.Header.Set("Origin", from)
		}
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		if strings.Contains(w.Body.String(), key) {
			t.Fatal("key returned")
		}
		return w
	}
	body := func(k string) string { b, _ := json.Marshal(map[string]string{"clave": k}); return string(b) }
	login := func(s *Server, k string) *http.Cookie {
		t.Helper()
		w := req(s, "POST", "/auth/pilot", body(k), origin, nil, 200)
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookie {
				if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Value == k {
					t.Fatal("bad session cookie")
				}
				return c
			}
		}
		t.Fatal("session missing")
		return nil
	}
	req(pilot, "GET", "/auth/google/start", "", "", nil, 404)
	req(pilot, "GET", CallbackPath, "", "", nil, 404)
	req(g, "POST", "/auth/pilot", body(key), origin, nil, 404)
	req(pilot, "GET", "/auth/session", "", "", googleCookie, 401)
	req(pilot, "GET", "/api/workspaces", "", "", nil, 401)
	req(pilot, "POST", "/auth/pilot", body(key), "https://bad.example", nil, 403)
	req(pilot, "POST", "/auth/pilot", body(key), "", nil, 403)
	req(pilot, "POST", "/auth/pilot", `{"clave":"x","other":true}`, origin, nil, 400)
	for i := 0; i < 20; i++ {
		req(pilot, "POST", "/auth/pilot", body("wrong"), origin, nil, 401)
	}
	req(pilot, "POST", "/auth/pilot", body("wrong"), origin, nil, 429)
	c := login(pilot, key)
	req(g, "GET", "/auth/session", "", "", c, 401)
	req(pilot, "POST", "/api/workspaces", `{"nombre":"Negocio piloto","tipo":"mixed","moneda":"COP"}`, origin, c, 201)
	oldID := pilot.pilot.owner.ID
	// Restarting with a fresh digest invalidates old cookies but keeps businesses.
	key2 := strings.Repeat("abcdef0123456789", 4)
	restarted, err := NewPilot(ctx, origin, reg, digest(key2))
	if err != nil {
		t.Fatal(err)
	}
	if restarted.pilot.owner.ID != oldID {
		t.Fatal("pilot ID changed")
	}
	req(restarted, "GET", "/api/workspaces", "", "", c, 401)
	req(restarted, "POST", "/auth/pilot", body(key), origin, nil, 401)
	newCookie := login(restarted, key2)
	if w := req(restarted, "GET", "/api/workspaces", "", "", newCookie, 200); !strings.Contains(w.Body.String(), "Negocio piloto") {
		t.Fatal("business lost on rotation")
	}
	req(g, "GET", "/auth/session", "", "", googleCookie, 200)
	req(restarted, "DELETE", "/auth/session", "", origin, newCookie, 204)
	req(restarted, "GET", "/auth/session", "", "", newCookie, 401)
}
