package tenancy

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateTeamTransfer(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "registry.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { r.Close() }()
	owner, err := r.PreparePilotOwner(ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner, err = r.ResolvePilotGoogleIdentity(ctx, owner.ID, "owner-sub", "owner@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.CreateWorkspace(ctx, owner.ID, "Vantora", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.CreateWorkspace(ctx, owner.ID, "Otra tienda", "products", "COP")
	if err != nil {
		t.Fatal(err)
	}
	worker, err := r.ReserveRealMotorForOwner(ctx, owner.ID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ResolveInvitedGoogle(ctx, "unknown", "intruder@gmail.com", "Intruder"); !errors.Is(err, ErrNotFound) {
		t.Fatal("open signup", err)
	}
	invite, err := r.Invite(ctx, owner.ID, w.ID, "brother@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	brother, err := r.ResolveInvitedGoogle(ctx, "brother-sub", "brother@gmail.com", "Hermano")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.ResolveInvitedGoogle(ctx, "new-sub", "brother@gmail.com", "Impostor"); !errors.Is(err, ErrNotFound) {
		t.Fatal("email takeover", err)
	}
	if ws, err := r.Workspaces(ctx, brother.ID); err != nil || len(ws) != 0 {
		t.Fatal("access before acceptance", ws, err)
	}
	invs, err := r.PendingInvites(ctx, brother.ID)
	if err != nil || len(invs) != 1 || invs[0].ID != invite.ID {
		t.Fatal(invs, err)
	}
	if err = r.AcceptInvite(ctx, owner.ID, invite.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("wrong recipient", err)
	}
	if err = r.AcceptInvite(ctx, brother.ID, invite.ID); err != nil {
		t.Fatal(err)
	}
	if err = r.AcceptInvite(ctx, brother.ID, invite.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("invite replay", err)
	}
	if _, err = r.Workspace(ctx, brother.ID, other.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other store leaked", err)
	}
	if _, err = r.Invite(ctx, brother.ID, w.ID, "other@gmail.com"); !errors.Is(err, ErrNotFound) {
		t.Fatal("member invited", err)
	}
	if err = r.TransferWorkspace(ctx, owner.ID, w.ID, brother.ID, "wrong", false); !errors.Is(err, ErrTeamConflict) {
		t.Fatal("wrong confirmation", err)
	}
	if _, err = r.Invite(ctx, owner.ID, w.ID, "pending@gmail.com"); err != nil {
		t.Fatal(err)
	}
	if err = r.TransferWorkspace(ctx, owner.ID, w.ID, brother.ID, w.Name, false); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Workspace(ctx, owner.ID, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("former owner kept access", err)
	}
	if current, err := r.Workspace(ctx, brother.ID, w.ID); err != nil || current.Role != "owner" {
		t.Fatal(current, err)
	}
	if current, err := r.RealMotorForOwner(ctx, brother.ID, w.ID); err != nil || current != worker {
		t.Fatal("worker changed", current, err)
	}
	if _, err = r.Workspace(ctx, owner.ID, other.ID); err != nil {
		t.Fatal("other store lost", err)
	}
	if _, err = r.ResolveInvitedGoogle(ctx, "pending", "pending@gmail.com", "Pending"); !errors.Is(err, ErrNotFound) {
		t.Fatal("stale invitation", err)
	}
	if err = r.RenameWorkspace(ctx, brother.ID, w.ID, "Vantora Store"); err != nil {
		t.Fatal(err)
	}
	secret, err := r.IssueGoogleSession(ctx, brother.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := r.HasPrivateWorkspaceOwner(ctx, w.ID); err != nil || !ok {
		t.Fatal("binding restart", err)
	}
	if ok, err := r.GoogleSession(ctx, secret, brother.ID); err != nil || !ok {
		t.Fatal("google session lost", err)
	}
	if current, err := r.Workspace(ctx, brother.ID, w.ID); err != nil || current.Name != "Vantora Store" {
		t.Fatal(current, err)
	}
	// Reinvite the former owner and transfer back, preserving explicit collaborator access.
	invite, err = r.Invite(ctx, brother.ID, w.ID, "owner@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.AcceptInvite(ctx, owner.ID, invite.ID); err != nil {
		t.Fatal(err)
	}
	if err = r.TransferWorkspace(ctx, brother.ID, w.ID, owner.ID, "Vantora Store", true); err != nil {
		t.Fatal(err)
	}
	if current, err := r.Workspace(ctx, brother.ID, w.ID); err != nil || current.Role != "member" {
		t.Fatal(current, err)
	}
	if err = r.RemoveMember(ctx, owner.ID, w.ID, brother.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Workspace(ctx, brother.ID, w.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("removed member access", err)
	}
}
