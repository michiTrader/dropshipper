//go:build linux

package saasauth

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestPrivatePilotPreviewReservations(t *testing.T) {
	ctx := context.Background()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	p, err := NewPilot(ctx, "https://saas.example.test", reg, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	sup, err := motorpreview.NewSupervisor("/bin/false")
	if err != nil {
		t.Fatal(err)
	}
	defer sup.Close()
	other, err := reg.ResolveGoogleIdentity(ctx, "other-pilot-test", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}
	makeWorkspace := func(owner, name string) string {
		t.Helper()
		w, e := reg.CreateWorkspace(ctx, owner, name, "products", "COP")
		if e != nil {
			t.Fatal(e)
		}
		return w.ID
	}
	a := makeWorkspace(p.pilot.owner.ID, "A")
	b := makeWorkspace(p.pilot.owner.ID, "B")
	foreign := makeWorkspace(other.ID, "Foreign")
	for _, ids := range [][]string{nil, {a, a}, {a, foreign}, {a, "unknown"}} {
		if p.ConfigurePrivatePilotPreview(ctx, sup, ids) == nil {
			t.Fatal("invalid selection accepted")
		}
		id, e := reg.TestMotorForMember(ctx, p.pilot.owner.ID, a)
		if id != "" || e != nil {
			t.Fatal("partial reservation", e)
		}
	}
	g, err := New("https://saas.example.test", reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if g.ConfigurePrivatePilotPreview(ctx, sup, []string{a}) == nil {
		t.Fatal("Google mode accepted")
	}
	if err = p.ConfigurePrivatePilotPreview(ctx, sup, []string{a, b}); err != nil {
		t.Fatal(err)
	}
	aID, err := reg.TestMotorForMember(ctx, p.pilot.owner.ID, a)
	if err != nil || aID == "" || p.testPanelReaders[aID] == nil {
		t.Fatal("A missing", err)
	}
	bID, err := reg.TestMotorForMember(ctx, p.pilot.owner.ID, b)
	if err != nil || bID == "" || aID == bID || p.testPanelReaders[bID] == nil {
		t.Fatal("B missing", err)
	}
	if err = p.ConfigurePrivatePilotPreview(ctx, sup, []string{a}); err != nil {
		t.Fatal(err)
	}
	if p.testPanelReaders[bID] != nil {
		t.Fatal("unselected worker remains available")
	}
}
