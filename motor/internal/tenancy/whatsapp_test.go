package tenancy

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWhatsAppConnectionValidation(t *testing.T) {
	base := WhatsAppConnectionInput{Name: "Ventas", Phone: "+12025550101", Channel: "cloud_api"}
	for _, in := range []WhatsAppConnectionInput{
		{Name: "", Phone: base.Phone, Channel: base.Channel},
		{Name: strings.Repeat("á", 121), Phone: base.Phone, Channel: base.Channel},
		{Name: "Ven\ntas", Phone: base.Phone, Channel: base.Channel},
		{Name: "Ventas\x00", Phone: base.Phone, Channel: base.Channel},
		{Name: base.Name, Phone: "", Channel: base.Channel},
		{Name: base.Name, Phone: "12025550101", Channel: base.Channel},
		{Name: base.Name, Phone: "+02025550101", Channel: base.Channel},
		{Name: base.Name, Phone: "+1202555", Channel: base.Channel},
		{Name: base.Name, Phone: "+1234567890123456", Channel: base.Channel},
		{Name: base.Name, Phone: "+1 202 555 0101", Channel: base.Channel},
		{Name: base.Name, Phone: "+120255５０101", Channel: base.Channel},
		{Name: base.Name, Phone: "+1202555010A", Channel: base.Channel},
		{Name: base.Name, Phone: base.Phone, Channel: "connected"},
	} {
		if _, err := validateWhatsAppConnection(in); !errors.Is(err, ErrOperationInvalid) {
			t.Errorf("invalid input accepted: %+v, err=%v", in, err)
		}
	}
	got, err := validateWhatsAppConnection(WhatsAppConnectionInput{Name: "  Ventas  ", Phone: " +12025550101 ", Channel: "cloud_api"})
	if err != nil || got != base {
		t.Fatalf("canonical trim: %+v, %v", got, err)
	}
	if _, err := validateWhatsAppConnection(WhatsAppConnectionInput{Name: strings.Repeat("á", 120), Phone: "+123456789012345", Channel: "web"}); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
}

func TestWhatsAppConnectionMigrationAndIsolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	reg, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	newUser := func(subject string) User {
		t.Helper()
		u, err := reg.ResolveGoogleIdentity(ctx, subject, subject+"@example.test", subject)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	a, b, outsider := newUser("owner-a"), newUser("owner-b"), newUser("outsider")
	createWorkspace := func(u User, name string) Workspace {
		t.Helper()
		w, err := reg.CreateWorkspace(ctx, u.ID, name, "mixed", "COP")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	w1, w2, w3 := createWorkspace(a, "Store A"), createWorkspace(a, "Services A"), createWorkspace(b, "Store B")
	if _, err := reg.db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", w1.ID, b.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	customer, err := reg.SaveCustomer(ctx, a.ID, w1.ID, "", CustomerInput{Name: "Existing customer"})
	if err != nil {
		t.Fatal(err)
	}
	// Old pilot DB lacks only the v4 WhatsApp table. Reopening must preserve
	// pre-existing registry and operation data and create the new table.
	if _, err := reg.db.Exec("DROP TABLE saas_whatsapp_connections"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { reg.Close() }()
	if got, err := reg.GetCustomer(ctx, a.ID, w1.ID, customer.ID); err != nil || got.Name != customer.Name {
		t.Fatalf("migration lost customer data: %+v %v", got, err)
	}
	in := WhatsAppConnectionInput{Name: "Ventas", Phone: "+12025550101", Channel: "cloud_api"}
	first, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, "", in)
	if err != nil || first.ID == "" || first.Status != "pending" || first.CreatedAt <= 0 || first.WhatsAppConnectionInput != in {
		t.Fatalf("register pending: %+v, %v", first, err)
	}
	secondIn := WhatsAppConnectionInput{Name: "Soporte", Phone: "+12025550102", Channel: "web"}
	second, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, "", secondIn)
	if err != nil || second.ID == first.ID || second.Status != "pending" {
		t.Fatalf("multiple numbers: %+v, %v", second, err)
	}
	otherIn := WhatsAppConnectionInput{Name: "Servicios", Phone: "+12025550103", Channel: "web"}
	other, err := reg.SaveWhatsAppConnection(ctx, a.ID, w2.ID, "", otherIn)
	if err != nil {
		t.Fatal(err)
	}

	// Same-workspace duplicates are blocked. Unverified metadata cannot
	// reserve or disclose another workspace's phone, including a separate
	// account: both may stage metadata until provider verification exists.
	duplicate := in
	duplicate.Phone = "  " + duplicate.Phone + " "
	if _, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, "", duplicate); !errors.Is(err, ErrWhatsAppConflict) {
		t.Fatalf("duplicate locally registered phone accepted: %v", err)
	}
	duplicate2, err := reg.SaveWhatsAppConnection(ctx, a.ID, w2.ID, "", duplicate)
	if err != nil || duplicate2.Status != "pending" || duplicate2.ID == first.ID {
		t.Fatalf("unverified phone reserved across a user's workspaces: %+v %v", duplicate2, err)
	}
	duplicate3, err := reg.SaveWhatsAppConnection(ctx, b.ID, w3.ID, "", duplicate)
	if err != nil || duplicate3.Status != "pending" || duplicate3.ID == first.ID {
		t.Fatalf("unverified phone reserved across accounts: %+v %v", duplicate3, err)
	}

	list, err := reg.ListWhatsAppConnections(ctx, b.ID, w1.ID, 100, 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("member list: %+v %v", list, err)
	}
	for _, c := range list {
		if c.ID != first.ID && c.ID != second.ID {
			t.Fatalf("other workspace connection leaked: %+v", c)
		}
	}
	for page := 0; page < 2; page++ {
		p, err := reg.ListWhatsAppConnections(ctx, b.ID, w1.ID, 1, page)
		if err != nil || len(p) != 1 || p[0].ID != list[page].ID {
			t.Fatalf("pagination %d: %+v %v", page, p, err)
		}
	}
	empty, err := reg.ListWhatsAppConnections(ctx, a.ID, w1.ID, 1, 2)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty page: %+v %v", empty, err)
	}
	for _, bounds := range [][2]int{{0, 0}, {101, 0}, {1, -1}, {1, 1000001}} {
		if _, err := reg.ListWhatsAppConnections(ctx, a.ID, w1.ID, bounds[0], bounds[1]); !errors.Is(err, ErrOperationInvalid) {
			t.Fatalf("invalid page accepted: %v", err)
		}
	}
	if _, err := reg.ListWhatsAppConnections(ctx, outsider.ID, w1.ID, 10, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider listed connections: %v", err)
	}
	if got, err := reg.GetWhatsAppConnection(ctx, b.ID, w1.ID, first.ID); err != nil || got.ID != first.ID {
		t.Fatalf("member cannot read record: %+v %v", got, err)
	}
	for _, pair := range []struct{ user, workspace, record string }{{outsider.ID, w1.ID, first.ID}, {a.ID, w2.ID, first.ID}, {b.ID, w1.ID, other.ID}} {
		if _, err := reg.GetWhatsAppConnection(ctx, pair.user, pair.workspace, pair.record); !errors.Is(err, ErrNotFound) {
			t.Fatalf("cross-workspace read: %v", err)
		}
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, b.ID, w1.ID, "", WhatsAppConnectionInput{Name: "Blocked", Phone: "+12025550104", Channel: "web"}); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatalf("member creation accepted: %v", err)
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, b.ID, w1.ID, first.ID, in); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatalf("member edit accepted: %v", err)
	}
	if err := reg.DisableWhatsAppConnection(ctx, b.ID, w1.ID, first.ID); !errors.Is(err, ErrCatalogForbidden) {
		t.Fatalf("member disable accepted: %v", err)
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, outsider.ID, w1.ID, "", in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider create accepted or exposed locally registered phone: %v", err)
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, a.ID, w2.ID, first.ID, in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace edit: %v", err)
	}
	if err := reg.DisableWhatsAppConnection(ctx, a.ID, w2.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-workspace disable: %v", err)
	}

	edited := in
	edited.Name = "Pedidos"
	changed, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, first.ID, edited)
	if err != nil || changed.Name != edited.Name || changed.ID != first.ID || changed.CreatedAt != first.CreatedAt || changed.Status != "pending" {
		t.Fatalf("rename pending: %+v %v", changed, err)
	}
	for _, immutable := range []WhatsAppConnectionInput{
		{Name: edited.Name, Phone: "+12025550104", Channel: edited.Channel},
		{Name: edited.Name, Phone: edited.Phone, Channel: "web"},
	} {
		if _, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, first.ID, immutable); !errors.Is(err, ErrOperationInvalid) {
			t.Fatalf("immutable phone/channel changed: %v", err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := reg.DisableWhatsAppConnection(ctx, a.ID, w1.ID, first.ID); err != nil {
			t.Fatalf("disable must be idempotent: %v", err)
		}
	}
	disabled, err := reg.GetWhatsAppConnection(ctx, b.ID, w1.ID, first.ID)
	if err != nil || disabled.Status != "disabled" || disabled.Name != edited.Name || disabled.Phone != in.Phone {
		t.Fatalf("disabled record should remain readable: %+v %v", disabled, err)
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, first.ID, edited); !errors.Is(err, ErrOperationInvalid) {
		t.Fatalf("disabled record edited/reactivated: %v", err)
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, "", in); !errors.Is(err, ErrWhatsAppConflict) {
		t.Fatalf("disabled local metadata constraint lost: %v", err)
	}
	if got, err := reg.GetWhatsAppConnection(ctx, a.ID, w2.ID, duplicate2.ID); err != nil || got.Status != "pending" {
		t.Fatalf("disabling affected another workspace: %+v %v", got, err)
	}

	// A second migration/restart keeps the disabled record and local uniqueness.
	if err := reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reg.GetWhatsAppConnection(ctx, a.ID, w1.ID, first.ID); err != nil || got.Status != "disabled" {
		t.Fatalf("disabled state lost on restart: %+v %v", got, err)
	}
	if got, err := reg.GetWhatsAppConnection(ctx, a.ID, w2.ID, other.ID); err != nil || got.Status != "pending" {
		t.Fatalf("other workspace changed: %+v %v", got, err)
	}
	if got, err := reg.GetWhatsAppConnection(ctx, b.ID, w3.ID, duplicate3.ID); err != nil || got.Status != "pending" {
		t.Fatalf("other account changed: %+v %v", got, err)
	}
	if _, err := reg.SaveWhatsAppConnection(ctx, a.ID, w1.ID, "", in); !errors.Is(err, ErrWhatsAppConflict) {
		t.Fatalf("local uniqueness lost on restart: %v", err)
	}

	// Database constraints protect against malformed or duplicated numbers
	// even if a future insertion bypasses Go validation.
	for _, row := range []struct{ workspace, phone, channel, status string }{
		{w1.ID, in.Phone, "web", "pending"},
		{w3.ID, "12025550105", "web", "pending"},
		{w3.ID, "+12025550X05", "web", "pending"},
		{w3.ID, "+02025550105", "web", "pending"},
		{w3.ID, "+12025550105", "other", "pending"},
		{w3.ID, "+12025550105", "cloud_api", "connected"},
		{"missing", "+12025550105", "web", "pending"},
	} {
		if _, err := reg.db.Exec(`INSERT INTO saas_whatsapp_connections VALUES(?,?,?,?,?,?,?,?)`,
			row.workspace, "test-direct", "Direct", row.phone, row.channel, row.status, 1, 1); err == nil {
			t.Fatalf("invalid direct insert accepted: %+v", row)
		}
	}
}
