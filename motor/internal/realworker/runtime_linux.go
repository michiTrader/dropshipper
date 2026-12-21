//go:build linux

package realworker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
	"golang.org/x/sys/unix"
)

const prefix = "dropshipper-real-worker-"

func StatePath(id string) string  { return "/var/lib/" + prefix + id }
func SocketPath(id string) string { return "/run/" + prefix + id + ".sock" }

// Serve runs only the bounded Motor IPC. Systemd owns the Unix
// listener; this process never opens a TCP listener or initializes integrations.
func Serve(ctx context.Context, id string) error {
	if !ValidID(id) || os.Geteuid() == 0 || os.Getenv("STATE_DIRECTORY") != StatePath(id) {
		return errors.New("worker must run under its dedicated non-root systemd identity and state directory")
	}
	ln, err := activatedListener(id)
	if err != nil {
		return err
	}
	defer ln.Close()
	key, err := readCredential(id)
	if err != nil {
		return err
	}
	if err := prepareState(StatePath(id), id); err != nil {
		return err
	}
	st, err := store.Open(StatePath(id))
	if err != nil {
		return errors.New("worker database unavailable")
	}
	defer st.Close()
	handler, err := NewStoreHandler(id, key, st)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 8 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 4096,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
			return err
		}
		return nil
	}
}

func activatedListener(id string) (net.Listener, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("worker requires exactly one systemd socket")
	}
	f := os.NewFile(3, "systemd-worker-listener")
	defer f.Close()
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, errors.New("worker socket unavailable")
	}
	if addr, ok := ln.Addr().(*net.UnixAddr); !ok || addr.Net != "unix" || addr.Name != SocketPath(id) {
		ln.Close()
		return nil, errors.New("worker socket identity mismatch")
	}
	info, err := os.Lstat(SocketPath(id))
	if err != nil || info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0660 ||
		info.Sys().(*syscall.Stat_t).Uid != 0 {
		ln.Close()
		return nil, errors.New("worker socket must be root-owned mode 0660")
	}
	return ln, nil
}

func readCredential(id string) (string, error) {
	dir := os.Getenv("CREDENTIALS_DIRECTORY")
	expected := "/run/credentials/dropshipper-real-worker@" + id + ".service"
	if dir != expected {
		return "", errors.New("worker credentials must be provided by systemd")
	}
	return readCredentialFile(filepath.Join(dir, "ipc.key"), uint32(os.Geteuid()))
}

// systemd >=254 can grant DynamicUser access with a POSIX ACL instead of
// chown(2). stat then reports root ownership and mode 0440 (ACL mask), even
// though the owning group has no access. Check the actual ACL, not just mode.
func credentialACLAllowsOnlyWorker(acl []byte, uid uint32) bool {
	// Linux system.posix_acl_access: little-endian version 2 and five
	// eight-byte entries (tag, permissions, ID). No other named users/groups.
	if uid == 0 || len(acl) != 4+5*8 || binary.LittleEndian.Uint32(acl) != 2 {
		return false
	}
	type entry struct {
		tag, perm uint16
		id        uint32
	}
	undefined := ^uint32(0)
	expected := []entry{
		{1, 4, undefined},  // owner: read
		{2, 4, uid},        // named service user: read
		{4, 0, undefined},  // owning group: none
		{16, 4, undefined}, // mask: read
		{32, 0, undefined}, // others: none
	}
	for n, want := range expected {
		b := acl[4+n*8:]
		got := entry{binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint16(b[2:]), binary.LittleEndian.Uint32(b[4:])}
		if got != want {
			return false
		}
	}
	return true
}

func readCredentialFile(path string, uid uint32) (string, error) {
	// Open first and check the same descriptor we read, rejecting symlinks
	// and not blocking on an unexpected FIFO.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", errors.New("worker credential cannot be opened")
	}
	f := os.NewFile(uintptr(fd), "worker-credential")
	defer f.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG ||
		st.Nlink != 1 || (st.Size != 64 && st.Size != 65) {
		return "", errors.New("invalid worker credential type, link count or length")
	}
	mode := st.Mode & 07777
	switch {
	case mode == 0400 && st.Uid == uid:
		// Older systemd: owner is the service user, no group/other access.
	case mode == 0440 && st.Uid == 0 && st.Gid == 0:
		// Newer systemd: root owns file; only the named service UID may read.
		var acl [4 + 5*8]byte
		n, err := unix.Fgetxattr(fd, "system.posix_acl_access", acl[:])
		if err != nil || n != len(acl) || !credentialACLAllowsOnlyWorker(acl[:n], uid) {
			return "", errors.New("worker credential ACL does not exclusively authorize its service user")
		}
	default:
		return "", fmt.Errorf("invalid worker credential ownership or mode (mode %04o, owner %d, group %d)", mode, st.Uid, st.Gid)
	}
	b, err := io.ReadAll(io.LimitReader(f, 66))
	if err != nil || int64(len(b)) != st.Size {
		return "", errors.New("worker credential cannot be read")
	}
	defer clear(b)
	key := strings.TrimSuffix(string(b), "\n")
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	return key, nil
}

// prepareState refuses unrelated data, an unmarked non-empty directory,
// symlinked database files and multiple link references. The StateDirectory
// alias itself may be a systemd-managed symlink for DynamicUser.
func prepareState(dir, id string) error {
	if !ValidID(id) {
		return errors.New("invalid worker identity")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 ||
		info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("worker state must be owned by its service account, mode 0700")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	marker := filepath.Join(dir, ".worker-id")
	if len(entries) == 0 {
		f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(f, id)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	for _, e := range entries {
		switch e.Name() {
		case ".worker-id", "dropshipper.db", "dropshipper.db-wal", "dropshipper.db-shm", "dropshipper.db-journal":
		default:
			return errors.New("unexpected file in isolated worker state")
		}
		i, err := e.Info()
		if err != nil || !i.Mode().IsRegular() || i.Mode().Perm() != 0600 ||
			i.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || i.Sys().(*syscall.Stat_t).Nlink != 1 {
			return errors.New("unsafe file in isolated worker state")
		}
	}
	i, err := os.Lstat(marker)
	if err != nil || i.Size() != int64(len(id)+1) {
		return errors.New("worker state identity mismatch")
	}
	b, err := os.ReadFile(marker)
	if err != nil || !bytes.Equal(b, []byte(id+"\n")) {
		return errors.New("worker state identity mismatch")
	}
	return nil
}
