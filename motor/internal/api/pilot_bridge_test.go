package api

import (
	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivatePilotBridgeLogin(t *testing.T) {
	token, key := strings.Repeat("a", 64), strings.Repeat("b", 64)
	e := newEnv(t, token)
	e.srv.CloudPanelOrigin = "https://pilot.example.test"
	e.srv.PrivatePilotBridgeKey = key
	h := e.srv.Handler()
	req := func(remote, secret, forwarded, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://pilot.example.test"+pilotbridge.Path, nil)
		r.RemoteAddr = remote
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set(pilotbridge.KeyHeader, secret)
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, w := range []*httptest.ResponseRecorder{
		req("127.0.0.1:1234", "", "", "https://pilot.example.test"),
		req("127.0.0.1:1234", token, "", "https://pilot.example.test"),
		req("192.0.2.1:1234", key, "", "https://pilot.example.test"),
		req("127.0.0.1:1234", key, "192.0.2.1", "https://pilot.example.test"),
		req("127.0.0.1:1234", key, "", "https://other.example.test"),
	} {
		if w.Code == 200 || len(w.Result().Cookies()) != 0 {
			t.Fatal("unauthorized cookie", w.Code)
		}
	}
	w := req("127.0.0.1:1234", key, "", "https://pilot.example.test")
	cs := w.Result().Cookies()
	if w.Code != 200 || len(cs) != 1 || !cs[0].Secure || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode || strings.Contains(cs[0].Value, token) || strings.Contains(cs[0].Value, key) {
		t.Fatal("session not established", w.Code)
	}
	r := httptest.NewRequest("GET", "http://pilot.example.test/api/contactos", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.AddCookie(cs[0])
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != 200 {
		t.Fatal("real API access failed", out.Code)
	}
	e.srv.PrivatePilotBridgeKey = ""
	if w := req("127.0.0.1:1234", key, "", "https://pilot.example.test"); w.Code != 404 {
		t.Fatal("disabled bridge accepted")
	}
}

func TestPrivatePilotMobileLoginHint(t *testing.T) {
	token := strings.Repeat("a", 64)
	e := newEnv(t, token)
	e.srv.CloudPanelOrigin = "https://pilot.example.test"
	for _, enabled := range []bool{false, true} {
		e.srv.PrivatePilotBridgeKey = ""
		if enabled {
			e.srv.PrivatePilotBridgeKey = strings.Repeat("b", 64)
		}
		for _, path := range []string{"/api/acceso/sesion", "/api/estado"} {
			method := "GET"
			if path == "/api/acceso/sesion" {
				method = "POST"
			}
			r := httptest.NewRequest(method, "http://pilot.example.test"+path, nil)
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set("X-Forwarded-Proto", "https")
			r.Header.Set("Origin", "https://pilot.example.test")
			w := httptest.NewRecorder()
			e.srv.Handler().ServeHTTP(w, r)
			expected := `"enlace_saas_privado":false`
			if enabled {
				expected = `"enlace_saas_privado":true`
			}
			if w.Code != 401 || !strings.Contains(w.Body.String(), expected) || strings.Contains(w.Body.String(), token) || len(w.Result().Cookies()) != 0 {
				t.Fatalf("mobile login hint: %d %s", w.Code, w.Body.String())
			}
		}
	}
}
