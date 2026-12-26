//go:build linux

package saasauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestPrivatePilotAutoWorkspace(t *testing.T) {
	ctx := context.Background()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	const origin = "https://saas.example.test"
	p, err := NewPilot(ctx, origin, reg, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.ResolveGoogleIdentity(ctx, "auto-other", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reg.CreatePilotWorkspaceWithTestMotor(ctx, other.ID, "Foreign", "products", "COP"); err == nil {
		t.Fatal("non-pilot creation accepted")
	}
	old, err := reg.CreateWorkspace(ctx, p.pilot.owner.ID, "Existing", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	sup, err := motorpreview.NewSupervisor("/bin/false")
	if err != nil {
		t.Fatal(err)
	}
	defer sup.Close()
	if err = p.EnablePrivatePilotAutoPreview(sup); err != nil {
		t.Fatal(err)
	}
	g, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if g.EnablePrivatePilotAutoPreview(sup) == nil {
		t.Fatal("Google auto accepted")
	}
	token, err := reg.IssueSession(ctx, p.pilot.owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h := p.Handler()
	request := func(method, path, body string, authenticated bool) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		if authenticated {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const body = `{"nombre":"Nuevo","tipo":"products","moneda":"COP"}`
	if w := request("POST", "/api/workspaces", body, false); w.Code != 401 {
		t.Fatalf("anonymous creation: %d", w.Code)
	}
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		w := request("POST", "/api/workspaces", body, true)
		if w.Code != 201 {
			t.Fatalf("creation: %d %s", w.Code, w.Body)
		}
		var workspace tenancy.Workspace
		if json.Unmarshal(w.Body.Bytes(), &workspace) != nil {
			t.Fatal("invalid response")
		}
		id, e := reg.TestMotorForMember(ctx, p.pilot.owner.ID, workspace.ID)
		if e != nil || id == "" || seen[id] || p.testPanelReader(id) == nil || p.testMotorReader(id) == nil {
			t.Fatal("missing or duplicate worker", e)
		}
		seen[id] = true
		if w := request("GET", "/saas/motor/"+workspace.ID+"/", "", true); w.Code != 200 {
			t.Fatalf("panel: %d", w.Code)
		}
	}
	if w := request("POST", "/api/workspaces", body, true); w.Code != 409 {
		t.Fatalf("capacity: %d", w.Code)
	}
	all, err := reg.Workspaces(ctx, p.pilot.owner.ID)
	if err != nil || len(all) != 9 {
		t.Fatal("partial creation", len(all), err)
	}
	id, err := reg.TestMotorForMember(ctx, p.pilot.owner.ID, old.ID)
	if err != nil || id != "" {
		t.Fatal("old workspace changed")
	}
	// Restarting the server does not remove existing reservations.
	restarted, err := NewPilot(ctx, origin, reg, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err = restarted.EnablePrivatePilotAutoPreview(sup); err != nil {
		t.Fatal(err)
	}
	for _, w := range all {
		if w.ID == old.ID {
			continue
		}
		id, e := reg.TestMotorForMember(ctx, p.pilot.owner.ID, w.ID)
		if e != nil || !seen[id] || restarted.testPanelReader(id) == nil {
			t.Fatal("reservation lost")
		}
	}
}
