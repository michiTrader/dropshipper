package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPanelSessionRecoveryAndPersistence(t *testing.T) {
	e := newEnv(t, "secret-token-1")
	request := func(method, path, remote, cookie, token string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost:8080"+path, nil)
		r.RemoteAddr = remote
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w
	}
	// A stale shortcut or forgotten token must never lock out the local owner.
	w := request("POST", "/api/acceso/sesion", "127.0.0.1:5000", "", "old-token")
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatalf("local recovery: %d %s", w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != int(panelSessionLife.Seconds()) || strings.Contains(c.Value, "secret-token-1") {
		t.Fatal("session must persist without exposing the token")
	}
	// The same cookie also works with a fresh handler after a Motor restart.
	e.h = e.srv.Handler()
	cookie := c.Name + "=" + c.Value
	if w := request("GET", "/api/estado", "203.0.113.9:5000", cookie, ""); w.Code != 200 {
		t.Fatalf("session after restart: %d", w.Code)
	}
	if w := request("POST", "/api/acceso/sesion", "203.0.113.9:5000", "", "wrong-token"); w.Code != 401 {
		t.Fatalf("remote recovery must require token: %d", w.Code)
	}
	if w := request("POST", "/api/acceso/sesion", "203.0.113.9:5000", "", "secret-token-1"); w.Code != 200 {
		t.Fatalf("mobile login: %d", w.Code)
	}
	if w := request("GET", "/api/estado", "203.0.113.9:5000", cookie+"tampered", ""); w.Code != 401 {
		t.Fatalf("tampered session: %d", w.Code)
	}
	if w := request("PUT", "/api/ajustes/general", "127.0.0.1:5000", cookie, ""); w.Code != 200 {
		t.Fatalf("settings with session: %d", w.Code)
	}
	changed := e.do("PUT", "/api/ajustes/general", map[string]any{"token_admin": "new-token-2"}, "Authorization", "Bearer secret-token-1")
	if changed.Code != 200 {
		t.Fatalf("change token: %d", changed.Code)
	}
	if w := request("GET", "/api/estado", "203.0.113.9:5000", cookie, ""); w.Code != 401 {
		t.Fatalf("old session must be revoked: %d", w.Code)
	}
	logout := request("DELETE", "/api/acceso/sesion", "203.0.113.9:5000", cookie, "")
	if logout.Code != 200 || logout.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout must remove the session cookie")
	}
}

func TestPanelRecoveryRejectsProxyAndForeignOrigin(t *testing.T) {
	e := newEnv(t, "secret-token-1")
	for _, tc := range []struct {
		name, host, header, value string
	}{
		{"proxy", "localhost:8080", "X-Forwarded-For", "203.0.113.9"},
		{"public host", "panel.example", "", ""},
		{"foreign origin", "localhost:8080", "Origin", "https://other.example"},
		{"cross site", "localhost:8080", "Sec-Fetch-Site", "cross-site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://"+tc.host+"/api/acceso/sesion", nil)
			r.RemoteAddr = "127.0.0.1:5000"
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			w := httptest.NewRecorder()
			e.h.ServeHTTP(w, r)
			if w.Code != 401 && w.Code != 403 {
				t.Fatalf("recovery must be refused: %d", w.Code)
			}
		})
	}
	// An expired cookie cannot restore a session, even with a valid signature.
	payload := "1"
	r := httptest.NewRequest("GET", "/api/estado", nil)
	r.AddCookie(&http.Cookie{Name: panelCookie, Value: payload + "." + panelSignature("secret-token-1", payload)})
	if e.srv.validPanelSession(r, "secret-token-1") {
		t.Fatal("expired session accepted")
	}
	// Internet access gets a Secure cookie behind ngrok's HTTPS proxy.
	r = httptest.NewRequest("POST", "http://panel.example/api/acceso/sesion", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("Origin", "https://panel.example")
	r.Header.Set("Authorization", "Bearer secret-token-1")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != 200 || !w.Result().Cookies()[0].Secure || !w.Result().Cookies()[0].Expires.After(time.Now()) {
		t.Fatal("HTTPS login must create a secure persistent cookie")
	}
	// Cookies cannot authorize a cross-origin write, even if supplied directly.
	r = httptest.NewRequest("PUT", "https://panel.example/api/ajustes/general", nil)
	r.AddCookie(w.Result().Cookies()[0])
	r.Header.Set("Origin", "https://other.example")
	w = httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("cross-origin cookie authorization: %d", w.Code)
	}
}
