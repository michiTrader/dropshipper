package tenancy

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOperationsMigrationMemberAndDatabaseBoundary(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.ResolveGoogleIdentity(ctx, "a", "a@example.test", "A")
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.ResolveGoogleIdentity(ctx, "b", "b@example.test", "B")
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.CreateWorkspace(ctx, a.ID, "Mixed", "mixed", "COP")
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.CreateWorkspace(ctx, a.ID, "Other", "mixed", "COP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", w.ID, b.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err = r.db.Exec("DROP TABLE saas_order_lines; DROP TABLE saas_orders; DROP TABLE saas_customers"); err != nil {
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
	c, err := r.SaveCustomer(ctx, a.ID, w.ID, "", CustomerInput{Name: "Prueba"})
	if err != nil {
		t.Fatal(err)
	}
	price := int64(100)
	i, err := r.SaveCatalog(ctx, a.ID, w.ID, "", CatalogInput{Kind: "service", Name: "Diseño", PriceMinor: &price})
	if err != nil {
		t.Fatal(err)
	}
	in := DraftOrderInput{RequestKey: "test-request-0001", CustomerID: c.ID, Lines: []DraftLineInput{{ItemID: i.ID, Quantity: 2}}}
	o, err := r.CreateDraftOrder(ctx, a.ID, w.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if o.CustomerName != "Prueba" {
		t.Fatalf("customer name missing from draft: %q", o.CustomerName)
	}
	listed, err := r.ListDraftOrders(ctx, a.ID, w.ID, 25, 0)
	if err != nil || len(listed) != 1 || listed[0].CustomerName != "Prueba" {
		t.Fatalf("customer name missing from list: %v %v", listed, err)
	}
	if _, err = r.GetCustomer(ctx, b.ID, w.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = r.GetDraftOrder(ctx, b.ID, w.ID, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = r.SaveCustomer(ctx, b.ID, w.ID, c.ID, CustomerInput{Name: "No"}); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatal(err)
	}
	if _, err = r.CreateDraftOrder(ctx, b.ID, w.ID, in); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatal(err)
	}
	if _, err = r.db.Exec(`INSERT INTO saas_orders(workspace_id,id,customer_id,request_key,request_hash,status,currency,total_minor,created_at) VALUES(?,?,?,?,?,'draft','COP',100,1)`, other.ID, "cross", c.ID, "request-key-00001", digest("x")); err == nil {
		t.Fatal("foreign key allowed customer from other workspace")
	}
	if _, err = r.db.Exec(`INSERT INTO saas_order_lines(workspace_id,order_id,position,item_id,item_name,item_kind,quantity,unit_price_minor) VALUES(?,?,?,?,?,'service',1,1)`, other.ID, o.ID, 0, i.ID, "cross"); err == nil {
		t.Fatal("foreign key allowed line from other workspace")
	}
}
