//go:build linux

package motorpreview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestSyntheticStateIsolationAndRecovery(t *testing.T) {
	root, err := NewSyntheticStateRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idA, idB := strings.Repeat("a", 43), strings.Repeat("b", 43)
	a, err := OpenSyntheticState(root, idA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = OpenSyntheticState(root, idA); err == nil {
		t.Fatal("same worker opened twice")
	}
	b, err := OpenSyntheticState(root, idB)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []*SyntheticState{a, b} {
		if _, err = state.Store.EnsureContact(t.Context(), "synthetic-same", "Fixture", true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = a.Store.AddMessage(t.Context(), store.Message{Phone: "synthetic-same", Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "Synthetic A"}); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = OpenSyntheticState(root, idA)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err = OpenSyntheticState(root, idB)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, item := range []struct {
		s        *SyntheticState
		messages int64
	}{{a, 1}, {b, 0}} {
		got, e := item.s.Store.ReadTestMotorOverview(t.Context())
		if e != nil || got.Contacts != 1 || got.Messages != item.messages {
			t.Fatalf("state crossed or lost: %+v %v", got, e)
		}
	}
}

func TestSyntheticStateRefusesUnmarkedOrUnsafeDirectories(t *testing.T) {
	id := strings.Repeat("x", 43)
	if _, err := OpenSyntheticState(t.TempDir(), id); err == nil {
		t.Fatal("accepted unmarked root")
	}
	root, err := NewSyntheticStateRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = OpenSyntheticState(root, "../invalid"); err == nil {
		t.Fatal("invalid ID accepted")
	}
	// A preexisting instance directory without a marker must not be adopted.
	if err = os.Mkdir(filepath.Join(root, id), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenSyntheticState(root, id); err == nil {
		t.Fatal("adopted unmarked instance")
	}
	y := strings.Repeat("y", 43)
	state, err := OpenSyntheticState(root, y)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.Close(); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(root, y, "preview.sqlite")
	if err = os.Rename(db, db+".saved"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(db+".saved", db); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenSyntheticState(root, y); err == nil {
		t.Fatal("accepted symlink or unexpected file")
	}
}

func TestSyntheticStateRejectsWrongIdentity(t *testing.T) {
	root, err := NewSyntheticStateRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 43)
	state, err := OpenSyntheticState(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = state.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, id, "identity"), []byte(stateMarker+strings.Repeat("b", 43)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenSyntheticState(root, id); err == nil {
		t.Fatal("wrong identity accepted")
	}
}
