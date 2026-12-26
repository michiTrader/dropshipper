package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// This is a test of two separate Motor instances, not of a shared SaaS
// gateway. The same logical identifiers must not alias data across stores.
func TestCloudPanelSeparateBusinessInstances(t *testing.T) {
	ctx := t.Context()
	type instance struct {
		e           *env
		host, token string
		name        string
		cookie      *http.Cookie
	}
	makeInstance := func(host, token, name string) *instance {
		t.Helper()
		e := newEnvAt(t, token, filepath.Join(t.TempDir(), "dropshipper.db"))
		e.srv.CloudPanelOrigin = "https://" + host
		e.h = e.srv.Handler()
		return &instance{e: e, host: host, token: token, name: name}
	}
	a := makeInstance("a.invalid", strings.Repeat("a", 64), "Negocio alfa")
	b := makeInstance("b.invalid", strings.Repeat("b", 64), "Negocio beta")

	request := func(target *instance, method, host, path, token string, cookie *http.Cookie, body any) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		if body != nil {
			var err error
			raw, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, "http://"+host+path, bytes.NewReader(raw))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		target.e.h.ServeHTTP(w, r)
		return w
	}

	const phone = "sim-same-contact"
	const media = "same-file.txt"
	for _, x := range []*instance{a, b} {
		if _, err := x.e.srv.Store.EnsureContact(ctx, phone, x.name, true); err != nil {
			t.Fatal(err)
		}
		if _, err := x.e.srv.Store.AddMessage(ctx, store.Message{
			Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer,
			Kind: "text", Body: x.name + " mensaje",
		}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(x.e.srv.MediaDir, media), []byte(x.name+" archivo"), 0600); err != nil {
			t.Fatal(err)
		}
		login := request(x, "POST", x.host, "/api/acceso/sesion", x.token, nil, nil)
		if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
			t.Fatalf("login failed: %d", login.Code)
		}
		x.cookie = login.Result().Cookies()[0]
		save := request(x, "PUT", x.host, "/api/ajustes/negocio", "", x.cookie, map[string]string{"nombre_tienda": x.name})
		if save.Code != http.StatusOK {
			t.Fatalf("settings update failed: %d", save.Code)
		}
	}

	for _, pair := range [][2]*instance{{a, b}, {b, a}} {
		own, other := pair[0], pair[1]
		paths := []struct{ path, suffix string }{
			{"/api/contactos/" + phone + "/mensajes", " mensaje"},
			{"/media/" + media, " archivo"},
			{"/api/ajustes", ""},
		}
		for _, p := range paths {
			ok := request(own, "GET", own.host, p.path, "", own.cookie, nil)
			if ok.Code != 200 || !strings.Contains(ok.Body.String(), own.name+p.suffix) || strings.Contains(ok.Body.String(), other.name) {
				t.Fatalf("data isolation failed at %s: %d", p.path, ok.Code)
			}
			for _, bad := range []*httptest.ResponseRecorder{
				request(own, "GET", own.host, p.path, "", other.cookie, nil),
				request(own, "GET", own.host, p.path, other.token, nil, nil),
				request(own, "GET", own.host, p.path, "", nil, nil),
			} {
				if bad.Code != 401 || strings.Contains(bad.Body.String(), own.name) {
					t.Fatalf("cross-business credential or anonymous request accepted: %s %d", p.path, bad.Code)
				}
			}
			if w := request(own, "GET", other.host, p.path, own.token, nil, nil); w.Code != 403 {
				t.Fatalf("wrong origin accepted: %d", w.Code)
			}
		}
	}
}
