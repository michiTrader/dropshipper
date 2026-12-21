//go:build linux

package realworker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const prefix = "dropshipper-real-worker-"

func StatePath(id string) string  { return "/var/lib/" + prefix + id }
func SocketPath(id string) string { return "/run/" + prefix + id + ".sock" }

// Serve runs only the bounded, aggregate Motor IPC. Systemd owns the Unix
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
	handler, err := NewHandler(id, key, st.Stats)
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
	path := filepath.Join(dir, "ipc.key")
	i, err := os.Lstat(path)
	if err != nil || !i.Mode().IsRegular() || i.Mode().Perm() != 0400 || i.Size() > 65 || i.Size() < 64 ||
		i.Sys().(*syscall.Stat_t).Nlink != 1 {
		return "", errors.New("invalid worker credential file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("invalid worker credential file")
	}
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
