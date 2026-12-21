//go:build linux

package main

import (
	"path/filepath"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestReserveBindingRejectsLegacyAndNonOwner(t *testing.T) {
	ctx := t.Context()
	r, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	u, err := r.ResolveGoogleIdentity(ctx, "reserve-test", "reserve@example.test", "Test")
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.CreateWorkspace(ctx, u.ID, "Business", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range [][3]string{{u.ID, w.ID, w.ID}, {u.ID, w.ID, ""}, {"foreign", w.ID, "none"}, {u.ID, "missing", "none"}} {
		id, err := reserveBinding(ctx, r, item[0], item[1], item[2])
		if err == nil || id != "" {
			t.Fatal("unsafe reservation accepted")
		}
	}
	if id, err := r.RealMotorForOwner(ctx, u.ID, w.ID); err != nil || id != "" {
		t.Fatal("failed approval created binding", err)
	}
	id, err := reserveBinding(ctx, r, u.ID, w.ID, "none")
	if err != nil || !realworker.ValidReservationID(id) {
		t.Fatal("valid reservation rejected", err)
	}
	again, err := reserveBinding(ctx, r, u.ID, w.ID, "none")
	if err != nil || again != id {
		t.Fatal("repeat created different worker", err)
	}
}

func TestProvisionRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{{}, {"reserve"}, {"prepare-key", "../bad"}, {"check-reserved", "../bad"}, {"anything"}} {
		if err := provision(args); err == nil {
			t.Fatal("invalid command accepted")
		}
	}
}
