//go:build linux

package realworker

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestStateIsolationAndIdentity(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareState(a, "worker-A"); err != nil {
		t.Fatal(err)
	}
	if err := prepareState(b, "worker-B"); err != nil {
		t.Fatal(err)
	}
	open := func(dir string) *store.Store {
		// Test runner doesn't enforce the service umask; create the DB with
		// explicit owner-only mode before opening the real schema.
		f, err := os.OpenFile(filepath.Join(dir, "dropshipper.db"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		s, err := store.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	sa, sb := open(a), open(b)
	defer sa.Close()
	defer sb.Close()
	if _, err := sa.EnsureContact(context.Background(), "123", "Private A", false); err != nil {
		t.Fatal(err)
	}
	if err := sa.SetAIPaused(context.Background(), "123", true); err != nil {
		t.Fatal(err)
	}
	statsA, err := sa.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	statsB, err := sb.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if statsA.AIPaused != 1 || statsB.AIPaused != 0 {
		t.Fatal("worker isolation failed")
	}
	sa.Close()
	sb.Close()
	if err := prepareState(a, "worker-A"); err != nil {
		t.Fatal("restart rejected", err)
	}
	if err := prepareState(a, "worker-B"); err == nil {
		t.Fatal("wrong identity accepted")
	}
}

func TestStateRejectsUnexpectedAndUnsafeFiles(t *testing.T) {
	for _, mode := range []string{"unmarked", "symlink", "hardlink", "mode"} {
		t.Run(mode, func(t *testing.T) {
			d := t.TempDir()
			if err := os.Chmod(d, 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(d, "dropshipper.db")
			if mode != "unmarked" {
				if err := prepareState(d, "worker-A"); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "unmarked":
				if err := os.WriteFile(file, []byte("legacy"), 0600); err != nil {
					t.Fatal(err)
				}
			case "mode":
				// The release installer runs with umask 077. WriteFile's
				// creation mode is filtered by umask, so explicitly apply
				// the insecure mode to exercise the actual rejection path.
				if err := os.WriteFile(file, []byte("legacy"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(file, 0644); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(file)
				if err != nil || info.Mode().Perm() != 0644 {
					t.Fatalf("unsafe mode fixture not created: %v", err)
				}
			default:
				other := filepath.Join(t.TempDir(), "foreign.db")
				if err := os.WriteFile(other, []byte("foreign"), 0600); err != nil {
					t.Fatal(err)
				}
				var err error
				if mode == "symlink" {
					err = os.Symlink(other, file)
				} else {
					err = os.Link(other, file)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := prepareState(d, "worker-A"); err == nil {
				t.Fatal("accepted unsafe state")
			}
		})
	}
}

func TestRejectsNonSystemdLaunch(t *testing.T) {
	t.Setenv("LISTEN_PID", "")
	t.Setenv("LISTEN_FDS", "")
	if _, err := activatedListener("worker-A"); err == nil {
		t.Fatal("accepted missing activation")
	}
}

func TestAuthenticatedUnixRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipc.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		if os.Getenv("DS_REQUIRE_UNIX_SOCKET") != "1" && (errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)) {
			t.Skip("Unix socket prohibited by executor; require on Linux host with DS_REQUIRE_UNIX_SOCKET=1")
		}
		t.Fatal(err)
	}
	defer ln.Close()
	key := strings.Repeat("ab", 32)
	handler, err := NewHandler("worker-A", key, func(context.Context) (store.Stats, error) {
		return store.Stats{PendingApproval: 3}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	defer server.Close()
	go server.Serve(ln)
	dialer := net.Dialer{}
	dial := func(ctx context.Context) (net.Conn, error) { return dialer.DialContext(ctx, "unix", path) }
	snapshot, err := readOverview(context.Background(), "worker-A", key, dial)
	if err != nil || snapshot.Stats.PendingApproval != 3 {
		t.Fatalf("failed Unix IPC: %+v %v", snapshot, err)
	}
	if _, err = readOverview(context.Background(), "worker-B", key, dial); err == nil {
		t.Fatal("accepted wrong worker response")
	}
	if _, err = readOverview(context.Background(), "worker-A", strings.Repeat("cd", 32), dial); err == nil {
		t.Fatal("accepted wrong worker key")
	}
}

func TestCredentialACLCompatibility(t *testing.T) {
	const uid uint32 = 61000
	acl := make([]byte, 44)
	binary.LittleEndian.PutUint32(acl, 2)
	undefined := ^uint32(0)
	for i, e := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{1, 4, undefined}, {2, 4, uid}, {4, 0, undefined}, {16, 4, undefined}, {32, 0, undefined},
	} {
		b := acl[4+i*8:]
		binary.LittleEndian.PutUint16(b, e.tag)
		binary.LittleEndian.PutUint16(b[2:], e.perm)
		binary.LittleEndian.PutUint32(b[4:], e.id)
	}
	if !credentialACLAllowsOnlyWorker(acl, uid) {
		t.Fatal("systemd v254 ACL rejected")
	}
	if credentialACLAllowsOnlyWorker(acl, uid+1) {
		t.Fatal("foreign UID accepted")
	}
	for _, tc := range []struct {
		name   string
		offset int
		value  byte
	}{
		{"wrong version", 0, 3}, {"group read", 22, 4}, {"other read", 38, 4},
		{"owner write", 6, 6}, {"worker write", 14, 6}, {"mask write", 30, 6},
		{"not named user", 12, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := append([]byte(nil), acl...)
			bad[tc.offset] = tc.value
			if credentialACLAllowsOnlyWorker(bad, uid) {
				t.Fatal("unsafe ACL accepted")
			}
		})
	}
	if credentialACLAllowsOnlyWorker(append(append([]byte(nil), acl...), make([]byte, 8)...), uid) ||
		credentialACLAllowsOnlyWorker(acl[:43], uid) {
		t.Fatal("extra or truncated ACL accepted")
	}
}

func TestCredentialFileRejectsUnsafeModesAndLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ipc.key")
	key := strings.Repeat("ab", 32)
	if err := os.WriteFile(path, []byte(key+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	uid := uint32(os.Geteuid())
	if got, err := readCredentialFile(path, uid); err != nil || got != key {
		t.Fatalf("older systemd credential rejected: %v", err)
	}
	for _, mode := range []os.FileMode{0444, 0440, 0600, 0640, 0404} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := readCredentialFile(path, uid); err == nil {
			t.Fatalf("unsafe mode %o accepted", mode)
		}
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	if _, err := readCredentialFile(path, uid+1); err == nil {
		t.Fatal("foreign owner accepted")
	}
	symlink := filepath.Join(dir, "symlink")
	if err := os.Symlink(path, symlink); err != nil {
		t.Fatal(err)
	}
	if _, err := readCredentialFile(symlink, uid); err == nil {
		t.Fatal("symlink accepted")
	}
	if err := os.Link(path, filepath.Join(dir, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if _, err := readCredentialFile(path, uid); err == nil {
		t.Fatal("hardlink accepted")
	}
}
