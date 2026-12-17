package tenancy

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestCatalogMigrationAndMemberPermissions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ResolveGoogleIdentity(ctx, "owner", "a@example.test", "A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.ResolveGoogleIdentity(ctx, "member", "b@example.test", "B")
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.CreateWorkspace(ctx, a.ID, "Mixed", "mixed", "COP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", w.ID, b.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	// Simulate an existing v1 registry and apply the additive migration on reopen.
	if _, err = r.db.Exec("DROP TABLE saas_catalog_items"); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	price := int64(100)
	i, err := r.SaveCatalog(ctx, a.ID, w.ID, "", CatalogInput{Kind: "service", Name: "Consultoría", PriceMinor: &price})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.GetCatalog(ctx, b.ID, w.ID, i.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ListCatalog(ctx, b.ID, w.ID, 50, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = r.SaveCatalog(ctx, b.ID, w.ID, "", CatalogInput{Kind: "service", Name: "X", PriceMinor: &price}); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatal(err)
	}
	if err = r.ArchiveCatalog(ctx, b.ID, w.ID, i.ID); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatal(err)
	}
}
