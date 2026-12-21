package saasauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/pilotbridge"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestPrivateTeamsHTTPAndLegacyRevocation(t *testing.T) {
	ctx := t.Context()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	const origin = "https://pilot.example.test"
	key := strings.Repeat("b", 64)
	p := &privateGoogleProvider{identity: Identity{Subject: "owner", Email: "owner@gmail.com"}}
	s, err := NewPilotGoogle(ctx, origin, reg, strings.Repeat("a", 64), p, "owner@gmail.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.EnablePrivateTeams(); err != nil {
		t.Fatal(err)
	}
	owner, err := s.resolveGoogleLogin(ctx, p.identity)
	if err != nil {
		t.Fatal(err)
	}
	w, err := reg.CreateWorkspace(ctx, owner.ID, "Vantora", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.CreateWorkspace(ctx, owner.ID, "Personal", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigurePrivateLegacyBridge(ctx, w.ID, key); err != nil {
		t.Fatal(err)
	}
	ownerSession, err := reg.IssueGoogleSession(ctx, owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := reg.IssueSession(ctx, owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body, secret, bridge, from string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", from)
		if secret != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		if bridge != "" {
			r.Header.Set(pilotbridge.KeyHeader, bridge)
		}
		out := httptest.NewRecorder()
		s.Handler().ServeHTTP(out, r)
		return out
	}
	check := func(out *httptest.ResponseRecorder, code int) {
		t.Helper()
		if out.Code != code {
			t.Fatalf("wanted %d got %d: %s", code, out.Code, out.Body)
		}
	}
	base := "/api/workspaces/" + w.ID
	check(call("GET", base+"/team", "", recovery, "", origin), 403)
	check(call("POST", base+"/team/invitations", `{"correo":"brother@gmail.com"}`, ownerSession, "", "https://evil.example"), 403)
	check(call("GET", "/auth/internal/legacy-access", "", ownerSession, "", origin), 404)
	check(call("GET", "/auth/internal/legacy-access", "", ownerSession, key, origin), 204)
	check(call("GET", "/auth/internal/legacy-access", "", recovery, key, origin), 403)
	out := call("POST", base+"/team/invitations", `{"correo":"brother@gmail.com"}`, ownerSession, "", origin)
	check(out, 201)
	var invitation tenancy.TeamInvite
	if err = json.Unmarshal(out.Body.Bytes(), &invitation); err != nil {
		t.Fatal(err)
	}
	p.identity = Identity{Subject: "brother", Email: "brother@gmail.com", Name: "Brother"}
	brother, err := s.resolveGoogleLogin(ctx, p.identity)
	if err != nil {
		t.Fatal(err)
	}
	brotherSession, err := reg.IssueGoogleSession(ctx, brother.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	check(call("GET", "/auth/internal/legacy-access", "", brotherSession, key, origin), 403)
	check(call("POST", "/auth/team/invitations/"+invitation.ID, "", brotherSession, "", origin), 204)
	check(call("GET", "/auth/internal/legacy-access", "", brotherSession, key, origin), 204)
	check(call("GET", base+"/team", "", brotherSession, "", origin), 404)
	check(call("GET", "/api/workspaces/"+other.ID, "", brotherSession, "", origin), 404)
	check(call("POST", base+"/team/transfer", `{"destino":"`+brother.ID+`","confirmacion":"Vantora","conservar_acceso":false}`, ownerSession, "", origin), 204)
	check(call("GET", "/auth/internal/legacy-access", "", ownerSession, key, origin), 403)
	check(call("GET", "/auth/internal/legacy-access", "", brotherSession, key, origin), 204)
	check(call("GET", base+"/team", "", ownerSession, "", origin), 404)
	check(call("GET", base+"/team", "", brotherSession, "", origin), 200)
	check(call("GET", "/api/workspaces/"+other.ID, "", ownerSession, "", origin), 200)
	// Reconstruct both the owner policy and the binding after transfer.
	s, err = NewPilotGoogle(ctx, origin, reg, strings.Repeat("a", 64), p, "owner@gmail.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.EnablePrivateTeams(); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigurePrivateLegacyBridge(ctx, w.ID, key); err != nil {
		t.Fatal(err)
	}
	check(call("GET", "/auth/internal/legacy-access", "", brotherSession, key, origin), 204)
	check(call("DELETE", "/auth/session", "", brotherSession, "", origin), 204)
	check(call("GET", "/auth/internal/legacy-access", "", brotherSession, key, origin), 401)
}
