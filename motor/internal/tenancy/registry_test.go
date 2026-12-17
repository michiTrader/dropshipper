package tenancy

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRegistryIdentityWorkspaceAndSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { r.Close() }()
	ctx := context.Background()
	a, err := r.ResolveGoogleIdentity(ctx, "sub-a", "shared@example.test", "A")
	if err != nil {
		t.Fatal(err)
	}
	a2, err := r.ResolveGoogleIdentity(ctx, "sub-a", "changed@example.test", "A")
	if err != nil || a.ID != a2.ID {
		t.Fatalf("recurrent identity created a duplicate: %v", err)
	}
	b, err := r.ResolveGoogleIdentity(ctx, "sub-b", "changed@example.test", "B")
	if err != nil || a.ID == b.ID {
		t.Fatalf("accounts were merged by email: %v", err)
	}
	w1, err := r.CreateWorkspace(ctx, a.ID, "Vantora", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateWorkspace(ctx, a.ID, "Services", "services", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Workspace(ctx, b.ID, w1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("workspace leaked to another user")
	}
	if ws, err := r.Workspaces(ctx, a.ID); err != nil || len(ws) != 2 {
		t.Fatalf("multiple workspaces: %v %v", ws, err)
	}
	if _, err := r.CreateWorkspace(ctx, "missing", "orphan", "mixed", "COP"); err == nil {
		t.Fatal("orphan workspace was created")
	}
	var count int
	if err := r.db.QueryRow("SELECT count(*) FROM workspaces").Scan(&count); err != nil || count != 2 {
		t.Fatal("workspace transaction was not rolled back")
	}
	secret, err := r.IssueSession(ctx, a.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := r.db.QueryRow("SELECT token_hash FROM user_sessions").Scan(&stored); err != nil || stored == secret {
		t.Fatal("session secret was stored directly")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if u, err := r.SessionUser(ctx, secret); err != nil || u.ID != a.ID {
		t.Fatal("session did not survive restart")
	}
	if err := r.RevokeSession(ctx, secret); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SessionUser(ctx, secret); !errors.Is(err, ErrNotFound) {
		t.Fatal("revoked session accepted")
	}
}

func TestRefuseLegacyDatabase(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "dropshipper.db")); err == nil {
		t.Fatal("legacy database accepted")
	}
}
