package saasauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

type privateGoogleProvider struct {
	identity Identity
	mockProvider
}

func (p *privateGoogleProvider) Verify(ctx context.Context, code, verifier, nonce string) (Identity, error) {
	if _, e := p.mockProvider.Verify(ctx, code, verifier, nonce); e != nil {
		return Identity{}, e
	}
	return p.identity, nil
}

func TestPrivateGooglePreservesBusinessAndDevices(t *testing.T) {
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "registry.db")
	reg, e := tenancy.Open(db)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { reg.Close() }()
	origin := "https://saas.example.test"
	key := strings.Repeat("ab", 32)
	hash := sha256.Sum256([]byte(key))
	digest := hex.EncodeToString(hash[:])
	pilot, e := NewPilot(ctx, origin, reg, digest)
	if e != nil {
		t.Fatal(e)
	}
	owner := pilot.pilot.owner.ID
	w, e := reg.CreateWorkspace(ctx, owner, "Existing store", "products", "COP")
	if e != nil {
		t.Fatal(e)
	}
	p := &privateGoogleProvider{identity: Identity{Subject: "google-owner", Email: "owner@gmail.com", Name: "Owner"}}
	if _, e = NewPilotGoogle(ctx, origin, reg, digest, p, "owner@external.example", true); e == nil {
		t.Fatal("third party email bootstrap accepted")
	}
	s, e := NewPilotGoogle(ctx, origin, reg, digest, p, "owner@gmail.com", true)
	if e != nil {
		t.Fatal(e)
	}
	if s.pilot.owner.ID != owner {
		t.Fatal("new owner created")
	}
	call := func(s *Server, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		out := httptest.NewRecorder()
		s.Handler().ServeHTTP(out, r)
		return out
	}
	get := func(r *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range r.Result().Cookies() {
			if c.Name == name && c.Value != "" {
				return c
			}
		}
		t.Fatal("missing cookie", name, r.Code, r.Body.String())
		return nil
	}
	login := func(s *Server, status int) *http.Cookie {
		t.Helper()
		start := call(s, "GET", "/auth/google/start", "")
		if start.Code != 303 {
			t.Fatal(start.Code, start.Body.String())
		}
		cookie := get(start, stateCookie)
		path := CallbackPath + "?code=valid&state=" + url.QueryEscape(cookie.Value)
		out := call(s, "GET", path, "", cookie)
		if out.Code != status {
			t.Fatal(out.Code, out.Body.String())
		}
		if status != 303 {
			return nil
		}
		if out.Header().Get("Location") != "/saas/" {
			t.Fatal("wrong redirect")
		}
		return get(out, sessionCookie)
	}
	if out := call(s, "GET", "/auth/method", ""); !strings.Contains(out.Body.String(), "google_pilot") {
		t.Fatal(out.Body.String())
	}
	// A different verified Google email cannot claim the private pilot.
	p.identity.Email = "intruder@gmail.com"
	login(s, 403)
	p.identity.Email = "owner@gmail.com"
	a, b := login(s, 303), login(s, 303)
	if a.Value == b.Value {
		t.Fatal("shared device token")
	}
	for _, c := range []*http.Cookie{a, b} {
		if out := call(s, "GET", "/api/workspaces", "", c); out.Code != 200 || !strings.Contains(out.Body.String(), w.ID) {
			t.Fatal("existing business missing", out.Body.String())
		}
	}
	// Same verified email but different Google subject cannot take over.
	p.identity.Subject = "other-subject"
	login(s, 403)
	p.identity.Subject = "google-owner"
	if out := call(s, "DELETE", "/auth/session", "", a); out.Code != 204 {
		t.Fatal(out.Code)
	}
	if out := call(s, "GET", "/api/workspaces", "", a); out.Code != 401 {
		t.Fatal("logout did not revoke first device")
	}
	if out := call(s, "GET", "/api/workspaces", "", b); out.Code != 200 {
		t.Fatal("logout revoked second device")
	}
	// Restart using the same policy keeps the second device logged in.
	reg.Close()
	reg, e = tenancy.Open(db)
	if e != nil {
		t.Fatal(e)
	}
	s, e = NewPilotGoogle(ctx, origin, reg, digest, p, "owner@gmail.com", true)
	if e != nil {
		t.Fatal(e)
	}
	if out := call(s, "GET", "/api/workspaces", "", b); out.Code != 200 {
		t.Fatal("routine restart invalidated Google session")
	}
	s, e = NewPilotGoogle(ctx, origin, reg, digest, p, "owner@gmail.com", false)
	if e != nil {
		t.Fatal(e)
	}
	if out := call(s, "POST", "/auth/pilot", `{"clave":"`+key+`"}`); out.Code != 404 {
		t.Fatal("recovery key still accepted")
	}
	if out := call(s, "GET", "/api/workspaces", "", b); out.Code != 401 {
		t.Fatal("policy change did not revoke old session")
	}
	c := login(s, 303)
	if out := call(s, "GET", "/api/workspaces", "", c); out.Code != 200 || !strings.Contains(out.Body.String(), w.ID) {
		t.Fatal("business lost")
	}
	public, e := New(origin, reg, p)
	if e != nil {
		t.Fatal(e)
	}
	login(public, 403)
}

func TestPrivateGoogleRefusesExistingForeignIdentity(t *testing.T) {
	ctx := t.Context()
	reg, e := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer reg.Close()
	foreign, e := reg.ResolveGoogleIdentity(ctx, "claimed", "owner@gmail.com", "Foreign")
	if e != nil {
		t.Fatal(e)
	}
	p := &privateGoogleProvider{}
	s, e := NewPilotGoogle(ctx, "https://saas.example.test", reg, strings.Repeat("a", 64), p, "owner@gmail.com", true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.resolveGoogleLogin(ctx, Identity{Subject: "claimed", Email: "owner@gmail.com"}); e == nil {
		t.Fatal("merged foreign account")
	}
	if foreign.ID == s.pilot.owner.ID {
		t.Fatal("reassigned foreign account")
	}
}
