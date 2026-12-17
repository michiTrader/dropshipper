package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudPanelValidation(t *testing.T) {
	token := strings.Repeat("a", 64)
	for _, tc := range []struct {
		origin, bind, token string
		ok                  bool
	}{
		{"", "0.0.0.0", "", true},
		{"https://staging.example.com", "127.0.0.1", token, true},
		{"https://staging.example.com", "0.0.0.0", token, false},
		{"http://staging.example.com", "127.0.0.1", token, false},
		{"https://staging.example.com/", "127.0.0.1", token, false},
		{"https://staging.example.com?x=y", "127.0.0.1", token, false},
		{"https://user@staging.example.com", "127.0.0.1", token, false},
		{"https://staging.example.com", "127.0.0.1", "short", false},
	} {
		if err := ValidateCloudPanel(tc.origin, tc.bind, tc.token); (err == nil) != tc.ok {
			t.Errorf("origin=%q bind=%q: %v", tc.origin, tc.bind, err)
		}
	}
}

func TestCloudPanelRequiresAuthenticatedHTTPS(t *testing.T) {
	token := strings.Repeat("a", 64)
	e := newEnv(t, token)
	e.srv.CloudPanelOrigin = "https://staging.example.com"
	e.h = e.srv.Handler()
	request := func(method, path, host, remote, proto, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+host+path, nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-Proto", proto)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w
	}
	host := "staging.example.com"
	local := "127.0.0.1:12345"
	login := "/api/acceso/sesion"
	if w := request("POST", login, "localhost", local, "", "", nil); w.Code != 403 {
		t.Fatalf("loopback recovery allowed: %d", w.Code)
	}
	if w := request("POST", login, host, "203.0.113.1:12345", "https", token, nil); w.Code != 403 {
		t.Fatalf("forged forwarded HTTPS allowed: %d", w.Code)
	}
	if w := request("POST", login, host, local, "https", "", nil); w.Code != 401 {
		t.Fatalf("proxy without credentials allowed: %d", w.Code)
	}
	if w := request("GET", "/api/contactos?token="+token, host, local, "https", "", nil); w.Code != 400 {
		t.Fatalf("URL token accepted: %d", w.Code)
	}
	w := request("POST", login, host, local, "https", token, nil)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 || !w.Result().Cookies()[0].Secure {
		t.Fatalf("HTTPS login or secure cookie failed: %d", w.Code)
	}
	if w := request("GET", "/api/contactos", host, local, "https", "", w.Result().Cookies()[0]); w.Code != 200 {
		t.Fatalf("HTTPS session denied: %d", w.Code)
	}
	// Empty tokens must fail closed, including requests through a local proxy.
	empty := newEnv(t, "")
	empty.srv.CloudPanelOrigin = "https://staging.example.com"
	r := httptest.NewRequest("GET", "http://"+host+"/api/contactos", nil)
	r.RemoteAddr = local
	r.Header.Set("X-Forwarded-Proto", "https")
	w = httptest.NewRecorder()
	empty.srv.Handler().ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatalf("empty cloud token did not fail closed: %d", w.Code)
	}
}
