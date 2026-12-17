package tenancy

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInboxRoutingAndTransfer(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { r.Close() }()
	user := func(name string) User {
		t.Helper()
		u, err := r.ResolveGoogleIdentity(ctx, name, name+"@example.test", name)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	a, b, outsider := user("a"), user("b"), user("outsider")
	workspace := func(u User, name string) Workspace {
		t.Helper()
		w, err := r.CreateWorkspace(ctx, u.ID, name, "mixed", "COP")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	wa, wb := workspace(a, "A"), workspace(b, "B")
	if _, err := r.db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", wa.ID, b.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	conn := func(u User, w Workspace, phone string) WhatsAppConnection {
		t.Helper()
		c, err := r.SaveWhatsAppConnection(ctx, u.ID, w.ID, "", WhatsAppConnectionInput{Name: "Ventas", Phone: phone, Channel: "cloud_api"})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	ca, ca2, cb, cb2 := conn(a, wa, "+12025550101"), conn(a, wa, "+12025550102"), conn(b, wb, "+12025550101"), conn(b, wb, "+12025550103")
	verify := func(u User, w Workspace, c WhatsAppConnection, id string) {
		t.Helper()
		if _, err := r.SaveVerifiedWhatsAppCloud(ctx, u.ID, w.ID, c.ID, id, c.Phone, "synthetic-token", bytes.Repeat([]byte{1}, 32)); err != nil {
			t.Fatal(err)
		}
	}
	verify(a, wa, ca, "1234")
	verify(a, wa, ca2, "1235")
	verify(b, wb, cb2, "1236")
	var initial int64
	if err := r.db.QueryRow("SELECT claimed_at FROM saas_whatsapp_cloud_route_epochs WHERE workspace_id=? AND connection_id=?", wa.ID, ca.ID).Scan(&initial); err != nil {
		t.Fatal(err)
	}
	// Advance first claim into past for deterministic event timestamps.
	epoch := time.Now().Unix() - 60
	if _, err := r.db.Exec("UPDATE saas_whatsapp_cloud_route_epochs SET claimed_at=?", epoch); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	msg := func(provider, id, sender, kind, body string, stamp int64) InboundMessage {
		return InboundMessage{provider, id, sender, kind, body, stamp}
	}
	put := func(m InboundMessage, want bool, wantErr error) {
		t.Helper()
		got, err := r.StoreInboundMessage(ctx, m)
		if got != want || !errors.Is(err, wantErr) {
			t.Fatalf("insert %s = %t,%v expected %t,%v", m.ProviderMessageID, got, err, want, wantErr)
		}
	}
	sender := "+12025550115"
	newer := msg("1234", "wamid.1", sender, "text", "latest", now-10)
	older := msg("1234", "wamid.2", sender, "text", "old", now-20)
	put(newer, true, nil)
	put(older, true, nil)
	put(newer, false, nil)
	dup := newer
	dup.Sender = "+12025550116"
	dup.Text = "changed"
	put(dup, false, nil)
	put(msg("1234", "pre-claim", sender, "text", "old tenant", epoch), false, nil)
	put(msg("999", "unknown", sender, "text", "not routed", now), false, ErrNotFound)
	put(msg("1235", "wamid.1", sender, "unsupported", "", now), true, nil) // IDs may repeat across provider phones, not tenants
	put(msg("1236", "wamid.1", sender, "text", "business B", now), true, nil)
	put(msg("1234", "bad", "2025550115", "text", "no +", now), false, ErrOperationInvalid)
	put(msg("1234", "bad", "+"+"12025550115", "text", "null\x00", now), false, ErrOperationInvalid)
	put(msg("1234", "bad", sender, "text", "future", now+3600), false, ErrOperationInvalid)
	get := func(u User, w Workspace) []Conversation {
		t.Helper()
		out, err := r.ListConversations(ctx, u.ID, w.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	la, lb := get(a, wa), get(b, wb)
	if len(la) != 2 || len(lb) != 1 || lb[0].LastMessage != "business B" {
		t.Fatalf("wrong scoped lists: %+v %+v", la, lb)
	}
	if la[0].ConnectionID != ca2.ID || la[1].ConnectionID != ca.ID || la[1].LastMessage != "latest" || la[1].LastMessageAt != now-10 {
		t.Fatalf("incorrect order or preview: %+v", la)
	}
	if len(get(b, wa)) != 2 {
		t.Fatal("member cannot read")
	}
	if _, err := r.ListConversations(ctx, outsider.ID, wa.ID, 10, 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("outsider", err)
	}
	if _, err := r.ListConversationMessages(ctx, a.ID, wa.ID, lb[0].ID, 10, 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-workspace detail", err)
	}
	if _, err := r.ListConversationMessages(ctx, a.ID, wa.ID, la[1].ID, 101, 0); !errors.Is(err, ErrOperationInvalid) {
		t.Fatal("bad page", err)
	}
	ma, err := r.ListConversationMessages(ctx, a.ID, wa.ID, la[1].ID, 1, 0)
	if err != nil || len(ma) != 1 || ma[0].Text != "latest" {
		t.Fatalf("newest messages %+v %v", ma, err)
	}
	ma, err = r.ListConversationMessages(ctx, b.ID, wa.ID, la[1].ID, 1, 1)
	if err != nil || len(ma) != 1 || ma[0].Text != "old" {
		t.Fatalf("member older page %+v %v", ma, err)
	}
	j, _ := json.Marshal(ma)
	if strings.Contains(string(j), "wamid.") || strings.Contains(string(j), "provider_phone_id") {
		t.Fatal("provider metadata disclosed")
	}
	// Refresh does not invalidate late events from within this same claim.
	verify(a, wa, ca, "1234")
	put(msg("1234", "late-within-claim", sender, "text", "late", now-5), true, nil)
	// After disabling, history remains, but new deliveries cannot route.
	if err := r.DisableWhatsAppConnection(ctx, a.ID, wa.ID, ca.ID); err != nil {
		t.Fatal(err)
	}
	put(msg("1234", "disabled", sender, "text", "not stored", now), false, ErrNotFound)
	if len(get(a, wa)) != 2 {
		t.Fatal("disabling lost history")
	}
	// Transfer same provider number to B. Older unseen and seen messages
	// are both ignored; new traffic routes to B without altering A.
	verify(b, wb, cb, "1234")
	var newEpoch int64
	if err := r.db.QueryRow("SELECT claimed_at FROM saas_whatsapp_cloud_route_epochs WHERE workspace_id=? AND connection_id=?", wb.ID, cb.ID).Scan(&newEpoch); err != nil {
		t.Fatal(err)
	}
	put(msg("1234", "unseen-old", sender, "text", "previous owner", newEpoch-1), false, nil)
	put(newer, false, nil)
	replayedFuture := newer
	replayedFuture.Timestamp = newEpoch + 1
	put(replayedFuture, false, nil)
	put(msg("1234", "new-after-transfer", sender, "text", "B new", newEpoch+1), true, nil)
	if len(get(a, wa)) != 2 || len(get(b, wb)) != 2 {
		t.Fatal("transfer mixed history")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	put(msg("1234", "new-after-transfer", sender, "text", "B new", newEpoch+1), false, nil)
	if len(get(a, wa)) != 2 || len(get(b, wb)) != 2 {
		t.Fatal("restart lost history")
	}
	if _, err := r.db.Exec("DELETE FROM workspaces WHERE id=?", wa.ID); err != nil {
		t.Fatal(err)
	}
	put(replayedFuture, false, nil)
	if len(get(b, wb)) != 2 {
		t.Fatal("replay after deletion changed new tenant history")
	}
}

func TestInboxMigrationBackfillsClaimEpoch(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO users VALUES('u','User',1);
		INSERT INTO workspaces VALUES('w','Workspace','mixed','COP',1);
		INSERT INTO memberships VALUES('w','u','owner',1);
		INSERT INTO saas_whatsapp_connections VALUES('w','c','Phone','+12025550101','cloud_api','pending',1,1);
		INSERT INTO saas_whatsapp_cloud_credentials VALUES('w','c','123','+12025550101',zeroblob(12),zeroblob(17),100)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	in := InboundMessage{"123", "synthetic-id", "+12025550102", "text", "existing claim", 101}
	if inserted, err := r.StoreInboundMessage(ctx, in); err != nil || !inserted {
		t.Fatal(inserted, err)
	}
	ls, err := r.ListConversations(ctx, "u", "w", 10, 0)
	if err != nil || len(ls) != 1 {
		t.Fatal(ls, err)
	}
}
