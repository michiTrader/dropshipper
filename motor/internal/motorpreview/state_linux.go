//go:build linux

package motorpreview

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const stateMarker = "dropshipper-synthetic-preview-v1\n"

// NewSyntheticStateRoot creates a brand-new private directory. It cannot mark
// an existing business directory as a test root.
func NewSyntheticStateRoot(parent string) (string, error) {
	if !filepath.IsAbs(parent) {
		return "", errors.New("synthetic state parent must be absolute")
	}
	root, err := os.MkdirTemp(parent, "ds-preview-state-")
	if err != nil {
		return "", err
	}
	if err = writeNewPrivate(filepath.Join(root, "synthetic-only"), stateMarker); err != nil {
		_ = os.RemoveAll(root)
		return "", err
	}
	return root, nil
}

type SyntheticState struct {
	Store *store.Store
	lock  *os.File
}

func (s *SyntheticState) Close() error {
	err := s.Store.Close()
	return errors.Join(err, s.lock.Close())
}

func writeNewPrivate(path, body string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func regularPrivate(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return errors.New("unsafe synthetic state file")
	}
	return nil
}

func readMarker(path, want string) error {
	if err := regularPrivate(path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != int64(len(want)) {
		return errors.New("invalid synthetic state marker")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != want {
		return errors.New("invalid synthetic state marker")
	}
	return nil
}

// OpenSyntheticState accepts only a root produced by NewSyntheticStateRoot
// and a reserved opaque worker ID. It does not accept a database path, import
// data, start the legacy Motor or open any existing unmarked state.
func OpenSyntheticState(root, id string) (*SyntheticState, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || len(id) != 43 || !validID.MatchString(id) {
		return nil, errors.New("invalid synthetic root or worker identity")
	}
	if err := checkPrivate(root, true); err != nil {
		return nil, err
	}
	if err := readMarker(filepath.Join(root, "synthetic-only"), stateMarker); err != nil {
		return nil, err
	}
	dir := filepath.Join(root, id)
	err := os.Mkdir(dir, 0700)
	created := err == nil
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if err = checkPrivate(dir, true); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(dir, "worker.lock")
	// The lock must not follow symlinks and cannot be shared across workers.
	fd, err := syscall.Open(lockPath, syscall.O_RDWR|syscall.O_CREAT|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	lock := os.NewFile(uintptr(fd), lockPath)
	fail := func(e error) (*SyntheticState, error) { _ = lock.Close(); return nil, e }
	if err = regularPrivate(lockPath); err != nil {
		return fail(err)
	}
	if err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail(fmt.Errorf("synthetic state already in use: %w", err))
	}
	marker := filepath.Join(dir, "identity")
	dbPath := filepath.Join(dir, "preview.sqlite")
	if created {
		if err = writeNewPrivate(marker, stateMarker+id+"\n"); err != nil {
			return fail(err)
		}
		if err = writeNewPrivate(dbPath, ""); err != nil {
			return fail(err)
		}
	}
	if err = readMarker(marker, stateMarker+id+"\n"); err != nil {
		return fail(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fail(err)
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "identity", "worker.lock", "preview.sqlite", "preview.sqlite-wal", "preview.sqlite-shm", "preview.sqlite-journal":
			if err = regularPrivate(filepath.Join(dir, entry.Name())); err != nil {
				return fail(err)
			}
		default:
			return fail(errors.New("unexpected synthetic state entry"))
		}
	}
	if err = regularPrivate(dbPath); err != nil {
		return fail(err)
	}
	st, err := store.OpenPath(dbPath)
	if err != nil {
		return fail(err)
	}
	return &SyntheticState{Store: st, lock: lock}, nil
}
