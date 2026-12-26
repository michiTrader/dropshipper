package api

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
)

func TestTeamPanelRejectsOldKeysAndRevokedSession(t *testing.T) {
	token, key := strings.Repeat("a", 64), strings.Repeat("b", 64)
	e := newEnv(t, token)
	e.srv.CloudPanelOrigin = "https://pilot.example.test"
	e.srv.PrivatePilotBridgeKey = key
	e.srv.TeamAccess = true
	active := true
	secret := strings.Repeat("s", 43)
	e.srv.teamAuthorizer = func(_ context.Context, v string) int {
		if active && v == secret {
			return 204
		}
		return 403
	}
	h := e.srv.Handler()
	call := func(method, path, cookie, bearer, bridge, source string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://pilot.example.test"+path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("Origin", source)
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		if bridge != "" {
			r.Header.Set(pilotbridge.KeyHeader, bridge)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	origin := e.srv.CloudPanelOrigin
	exp := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	old := panelCookie + "=" + exp + "." + panelSignature(token, exp)
	for _, w := range []*httptest.ResponseRecorder{call("GET", "/api/estado", old, "", "", origin), call("GET", "/api/estado", "", token, "", origin), call("POST", "/api/acceso/sesion", "", token, "", origin)} {
		if w.Code != 401 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := call("POST", pilotbridge.Path, "", "", key, origin); w.Code != 404 {
		t.Fatal("old bridge", w.Code)
	}
	if w := call("GET", "/api/estado", "", "", key, origin); w.Code != 200 {
		t.Fatal("root probe", w.Code, w.Body)
	}
	if w := call("GET", "/api/ajustes", "", "", key, origin); w.Code != 401 {
		t.Fatal("probe too broad", w.Code)
	}
	if w := call("POST", "/api/acceso/sesion", accountCookie+"="+secret, "", "", "https://evil.example"); w.Code != 403 {
		t.Fatal("cross origin", w.Code)
	}
	if w := call("POST", "/api/acceso/sesion", accountCookie+"="+secret, "", "", origin); w.Code != 200 {
		t.Fatal("login", w.Code, w.Body)
	}
	if w := call("GET", "/api/contactos", accountCookie+"="+secret, "", "", origin); w.Code != 200 {
		t.Fatal("member access", w.Code)
	}
	active = false
	if w := call("GET", "/api/contactos", accountCookie+"="+secret, "", "", origin); w.Code != 401 {
		t.Fatal("revoked still accepted", w.Code)
	}
}
