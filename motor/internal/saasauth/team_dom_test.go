package saasauth

import (
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrivateTeamDOM(t *testing.T) {
	if os.Getenv("DS_DOM_TEST") != "1" {
		t.Skip("set DS_DOM_TEST=1 with jsdom")
	}
	ctx := t.Context()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	var handler http.Handler
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	ts.StartTLS()
	defer ts.Close()
	s, err := NewPilotGoogle(ctx, ts.URL, reg, strings.Repeat("a", 64), &mockProvider{}, "owner@gmail.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.EnablePrivateTeams(); err != nil {
		t.Fatal(err)
	}
	owner, err := s.resolveGoogleLogin(ctx, Identity{Subject: "owner", Email: "owner@gmail.com"})
	if err != nil {
		t.Fatal(err)
	}
	w, err := reg.CreateWorkspace(ctx, owner.ID, "Vantora", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := reg.Invite(ctx, owner.ID, w.ID, "brother@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	brother, err := s.resolveGoogleLogin(ctx, Identity{Subject: "brother", Email: "brother@gmail.com", Name: "Brother"})
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.AcceptInvite(ctx, brother.ID, inv.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigurePrivateLegacyBridge(ctx, w.ID, strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	session, err := reg.IssueGoogleSession(ctx, owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler = s.Handler()
	cmd := exec.CommandContext(ctx, "node", "testdata/team-dom.cjs")
	cmd.Env = append(os.Environ(), "DS_TEST_ORIGIN="+ts.URL, "DS_TEST_SESSION="+session)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("team browser: %v\n%s", err, out)
	}
	t.Log(string(out))
}
