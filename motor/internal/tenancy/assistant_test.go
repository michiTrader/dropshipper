package tenancy

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssistantSettingsIsolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { r.Close() }()
	user := func(n string) User {
		t.Helper()
		u, e := r.ResolveGoogleIdentity(ctx, n, n+"@example.test", n)
		if e != nil {
			t.Fatal(e)
		}
		return u
	}
	owner, member, outsider := user("owner"), user("member"), user("other")
	workspace := func(u User, n string) Workspace {
		t.Helper()
		w, e := r.CreateWorkspace(ctx, u.ID, n, "mixed", "COP")
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	w, other, separate := workspace(owner, "Uno"), workspace(owner, "Dos"), workspace(outsider, "Tres")
	if _, err = r.db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", w.ID, member.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if got, e := r.GetAssistant(ctx, owner.ID, w.ID); e != nil || got != defaultAssistant() {
		t.Fatalf("default: %+v %v", got, e)
	}
	in := AssistantInput{Name: " Sofía ", Tone: "Cordial", Instructions: "Solo borradores.\nNo contactar clientes.", Mode: "manual"}
	got, err := r.SaveAssistant(ctx, owner.ID, w.ID, in)
	if err != nil || got.Name != "Sofía" || got.UpdatedAt == 0 {
		t.Fatalf("save: %+v %v", got, err)
	}
	if read, e := r.GetAssistant(ctx, member.ID, w.ID); e != nil || read != got {
		t.Fatalf("member read: %+v %v", read, e)
	}
	if _, e := r.SaveAssistant(ctx, member.ID, w.ID, in); !errors.Is(e, ErrCatalogForbidden) {
		t.Fatalf("member write: %v", e)
	}
	if _, e := r.GetAssistant(ctx, outsider.ID, w.ID); !errors.Is(e, ErrNotFound) {
		t.Fatalf("outsider read: %v", e)
	}
	if _, e := r.SaveAssistant(ctx, outsider.ID, w.ID, in); !errors.Is(e, ErrNotFound) {
		t.Fatalf("outsider write: %v", e)
	}
	if _, e := r.GetAssistant(ctx, owner.ID, separate.ID); !errors.Is(e, ErrNotFound) {
		t.Fatalf("owner cross-account: %v", e)
	}
	if read, e := r.GetAssistant(ctx, owner.ID, other.ID); e != nil || read != defaultAssistant() {
		t.Fatalf("other owned workspace: %+v %v", read, e)
	}
	for _, invalid := range []AssistantInput{
		{Name: "", Tone: "Cordial", Mode: "manual"},
		{Name: "Sofía", Tone: "", Mode: "manual"},
		{Name: "Sofía", Tone: "Cordial", Mode: "automatic"},
		{Name: "Sofía\n", Tone: "Cordial", Instructions: "bad\x00text", Mode: "manual"},
		{Name: strings.Repeat("á", 81), Tone: "Cordial", Mode: "manual"},
		{Name: "Sofía", Tone: "Cordial", Instructions: strings.Repeat("x", 4001), Mode: "off"},
	} {
		if _, e := r.SaveAssistant(ctx, owner.ID, w.ID, invalid); !errors.Is(e, ErrOperationInvalid) {
			t.Fatalf("accepted invalid %+v: %v", invalid, e)
		}
	}
	in.Mode = "off"
	updated, e := r.SaveAssistant(ctx, owner.ID, w.ID, in)
	if e != nil || updated.Mode != "off" {
		t.Fatalf("off: %+v %v", updated, e)
	}
	if _, e = r.db.Exec("UPDATE saas_assistant_settings SET mode='auto' WHERE workspace_id=?", w.ID); e == nil {
		t.Fatal("SQL accepted automatic mode")
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if read, e := r.GetAssistant(ctx, member.ID, w.ID); e != nil || read != updated {
		t.Fatalf("reopen persistence: %+v %v", read, e)
	}
	if _, e = r.db.Exec("DELETE FROM workspaces WHERE id=?", w.ID); e != nil {
		t.Fatal(e)
	}
	var count int
	if e = r.db.QueryRow("SELECT count(*) FROM saas_assistant_settings WHERE workspace_id=?", w.ID).Scan(&count); e != nil || count != 0 {
		t.Fatalf("cascade %d %v", count, e)
	}
}
