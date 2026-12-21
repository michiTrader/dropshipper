package tenancy

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestIsRealMotorReserved(t *testing.T) {
	ctx := t.Context()
	r, err := Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	u, err := r.ResolveGoogleIdentity(ctx, "rwm-test", "rwm@example.test", "Test")
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.CreateWorkspace(ctx, u.ID, "Business", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	if found, e := r.IsRealMotorReserved(ctx, strings.Repeat("A", 43)); e != nil || found {
		t.Fatal("unreserved worker recognized", e)
	}
	id, err := r.ReserveRealMotorForOwner(ctx, u.ID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found, e := r.IsRealMotorReserved(ctx, id); e != nil || !found {
		t.Fatal("owner reservation not recognized", e)
	}
	if _, err := r.db.ExecContext(ctx, "DELETE FROM memberships WHERE workspace_id=?", w.ID); err != nil {
		t.Fatal(err)
	}
	if found, e := r.IsRealMotorReserved(ctx, id); e != nil || found {
		t.Fatal("ownerless reservation recognized", e)
	}
}
