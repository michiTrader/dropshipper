package saasauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

type mockProvider struct {
	nonce, verifier string
	subject         string
	fail            bool
	calls           int
}

func (p *mockProvider) AuthorizationURL(state, nonce, verifier string) string {
	p.nonce, p.verifier = nonce, verifier
	return "https://accounts.example.test/auth?state=" + url.QueryEscape(state)
}
func (p *mockProvider) Verify(_ context.Context, code, verifier, nonce string) (Identity, error) {
	p.calls++
	if code != "valid" || nonce != p.nonce || verifier != p.verifier || p.fail {
		return Identity{}, errors.New("bad identity")
	}
	return Identity{Subject: p.subject, Email: "same@example.test", Name: p.subject}, nil
}

func TestLoginAndWorkspaceIsolation(t *testing.T) {
	registry, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	p := &mockProvider{subject: "a"}
	s, err := New("https://saas.example.test", registry, p)
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	request := func(method, path, body, origin string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://saas.example.test"+path, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	getCookie := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range w.Result().Cookies() {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("missing cookie %s on %d", name, w.Code)
		return nil
	}
	login := func() *http.Cookie {
		t.Helper()
		start := request("GET", "/auth/google/start", "", "")
		st := getCookie(start, stateCookie)
		if start.Code != 303 || !st.Secure || !st.HttpOnly || st.SameSite != http.SameSiteLaxMode || len(p.verifier) < 43 {
			t.Fatal("OIDC request lacks browser binding or PKCE")
		}
		callback := CallbackPath + "?code=valid&state=" + url.QueryEscape(st.Value)
		if denied := request("GET", callback, "", ""); denied.Code != 400 {
			t.Fatal("callback without browser state accepted")
		}
		w := request("GET", callback, "", "", st)
		if w.Code != 303 || w.Header().Get("Location") != "/saas/" {
			t.Fatalf("callback failed: %d %s", w.Code, w.Body)
		}
		c := getCookie(w, sessionCookie)
		if !c.Secure || !c.HttpOnly || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("session cookie or cache security missing")
		}
		if replay := request("GET", callback, "", "", st); replay.Code != 400 {
			t.Fatal("OAuth state used twice")
		}
		return c
	}
	if r := request("GET", "/api/workspaces", "", ""); r.Code != 401 {
		t.Fatal("anonymous workspace access allowed")
	}
	a := login()
	origin := "https://saas.example.test"
	if r := request("POST", "/api/workspaces", `{"nombre":"Vantora","tipo":"products"}`, "https://other.example", a); r.Code != 403 {
		t.Fatal("cross-site create allowed")
	}
	var w1 tenancy.Workspace
	r := request("POST", "/api/workspaces", `{"nombre":"Vantora","tipo":"products"}`, origin, a)
	if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &w1) != nil {
		t.Fatalf("workspace creation: %d %s", r.Code, r.Body)
	}
	if r := request("POST", "/api/workspaces", `{"nombre":"Services","tipo":"services"}`, origin, a); r.Code != 201 {
		t.Fatalf("second workspace: %d %s", r.Code, r.Body)
	}
	p.subject = "b"
	b := login()
	if r := request("GET", "/api/workspaces/"+w1.ID, "", "", b); r.Code != 404 {
		t.Fatal("cross-account workspace access allowed")
	}
	if r := request("GET", "/api/workspaces", "", "", b); r.Code != 200 || strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatal("other account's workspace listed")
	}
	if r := request("DELETE", "/auth/session", "", origin, a); r.Code != 204 {
		t.Fatal("logout failed")
	}
	if r := request("GET", "/auth/session", "", "", a); r.Code != 401 {
		t.Fatal("revoked session accepted")
	}
}

func TestCancelledExpiredAndUnverifiedLogin(t *testing.T) {
	registry, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	p := &mockProvider{subject: "a", fail: true}
	s, _ := New("https://saas.example.test", registry, p)
	h := s.Handler()
	start := func() *http.Cookie {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "https://saas.example.test/auth/google/start", nil))
		return w.Result().Cookies()[0]
	}
	callback := func(c *http.Cookie, query string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "https://saas.example.test"+CallbackPath+"?state="+c.Value+"&"+query, nil)
		r.AddCookie(c)
		h.ServeHTTP(w, r)
		return w.Code
	}
	if callback(start(), "error=access_denied") != 400 || p.calls != 0 {
		t.Fatal("cancellation exchanged a token")
	}
	expired := start()
	pending := s.pending[expired.Value]
	pending.expires = time.Now().Add(-time.Second)
	s.pending[expired.Value] = pending
	if callback(expired, "code=valid") != 400 || p.calls != 0 {
		t.Fatal("expired OAuth state accepted")
	}
	if callback(start(), "code=valid") != 401 || p.calls != 1 {
		t.Fatal("unverified token accepted")
	}
	r := httptest.NewRequest("GET", "http://saas.example.test/auth/session", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.RemoteAddr = "203.0.113.2:42"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("spoofed internet proxy accepted")
	}
}
