//go:build linux

package realworker

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	credentialParent = "/etc/dropshipper"
	credentialDir    = "worker-credentials"
)

// ValidReservationID accepts only the opaque identifiers allocated by the
// tenancy registry, not business names or caller-supplied filesystem paths.
func ValidReservationID(id string) bool { return len(id) == 43 && ValidID(id) }

// LoadBrokerCredential is a trusted startup-only reader for the SaaS service.
// The broker and the systemd worker share a credential file, which is writable
// only by root. No credential is taken from the browser or logged.
func LoadBrokerCredential(id string) (string, error) {
	if os.Geteuid() == 0 || !ValidReservationID(id) {
		return "", errors.New("invalid worker broker identity")
	}
	dir, err := openCredentialDir(credentialParent, 0, uint32(os.Getegid()), false)
	if err != nil {
		return "", err
	}
	defer unix.Close(dir)
	return readBrokerKey(dir, id, 0, uint32(os.Getegid()))
}

// PrepareBrokerCredential generates a dedicated 256-bit key if none exists.
// It does not install/enable a unit, restart the broker, access any tenant DB,
// or return the key. The root operator must obtain id from an owner-authorized
// registry reservation first. Existing valid files are never overwritten.
func PrepareBrokerCredential(id string) error {
	if os.Geteuid() != 0 || !ValidReservationID(id) {
		return errors.New("root and a reserved worker identity are required")
	}
	group, err := user.LookupGroup("dropshipper-auth")
	if err != nil {
		return errors.New("worker broker group unavailable")
	}
	gid, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil || gid == 0 {
		return errors.New("invalid worker broker group")
	}
	dir, err := openCredentialDir(credentialParent, 0, uint32(gid), true)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	return prepareBrokerKey(dir, id, 0, uint32(gid))
}

// openCredentialDir anchors operations to a trusted directory descriptor. The
// canonical parent is /etc/dropshipper under the root-owned /etc; the parent
// itself may not be a symlink or writable by other users.
func openCredentialDir(parent string, uid, gid uint32, create bool) (int, error) {
	pfd, err := unix.Open(parent, unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_RDONLY, 0)
	if err != nil {
		return -1, errors.New("worker credential parent unavailable")
	}
	defer unix.Close(pfd)
	var st unix.Stat_t
	if unix.Fstat(pfd, &st) != nil || st.Uid != uid || st.Mode&0022 != 0 {
		return -1, errors.New("unsafe worker credential parent")
	}
	created := false
	if create {
		err := unix.Mkdirat(pfd, credentialDir, 0700)
		switch {
		case err == nil:
			created = true
		case !errors.Is(err, unix.EEXIST):
			return -1, errors.New("could not create worker credential directory")
		}
	}
	fd, err := unix.Openat(pfd, credentialDir, unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_RDONLY, 0)
	if err != nil {
		return -1, errors.New("worker credential directory unavailable")
	}
	ok := false
	defer func() {
		if !ok {
			unix.Close(fd)
		}
	}()
	if created {
		if unix.Fchown(fd, int(uid), int(gid)) != nil || unix.Fchmod(fd, 0750) != nil {
			return -1, errors.New("could not secure worker credential directory")
		}
	}
	if unix.Fstat(fd, &st) != nil || st.Uid != uid || st.Gid != gid || st.Mode&07777 != 0750 {
		return -1, errors.New("unsafe worker credential directory")
	}
	ok = true
	return fd, nil
}

func readBrokerKey(dir int, id string, uid, gid uint32) (string, error) {
	if !ValidReservationID(id) {
		return "", errors.New("invalid reserved worker identity")
	}
	// NONBLOCK prevents opening a malicious FIFO from blocking; no symlink can
	// redirect the read. Validate the actual opened file, not merely its path.
	fd, err := unix.Openat(dir, id+".key", unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return "", os.ErrNotExist
		}
		return "", errors.New("worker credential unavailable")
	}
	f := os.NewFile(uintptr(fd), "worker-credential")
	defer f.Close()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG ||
		st.Mode&07777 != 0640 || st.Uid != uid || st.Gid != gid || st.Nlink != 1 ||
		(st.Size != 64 && st.Size != 65) {
		return "", errors.New("unsafe worker credential")
	}
	b, err := io.ReadAll(io.LimitReader(f, 66))
	if err != nil || (len(b) != 64 && len(b) != 65) {
		return "", errors.New("worker credential unavailable")
	}
	defer clear(b)
	key := strings.TrimSuffix(string(b), "\n")
	if key != strings.ToLower(key) || ValidateKey(key) != nil {
		return "", errors.New("invalid worker credential")
	}
	return key, nil
}

func prepareBrokerKey(dir int, id string, uid, gid uint32) error {
	_, err := readBrokerKey(dir, id, uid, gid)
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return errors.New("worker key generation unavailable")
	}
	defer clear(random[:])
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return errors.New("worker file generation unavailable")
	}
	tmp := fmt.Sprintf(".worker-%x", suffix)
	fd, err := unix.Openat(dir, tmp, unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_CREAT|unix.O_EXCL, 0600)
	if err != nil {
		return errors.New("worker credential creation unavailable")
	}
	f := os.NewFile(uintptr(fd), "worker-credential-temp")
	defer unix.Unlinkat(dir, tmp, 0)
	defer f.Close()
	var encoded [65]byte
	hex.Encode(encoded[:64], random[:])
	encoded[64] = '\n'
	defer clear(encoded[:])
	if _, err = f.Write(encoded[:]); err != nil ||
		unix.Fchown(fd, int(uid), int(gid)) != nil ||
		unix.Fchmod(fd, 0640) != nil || f.Sync() != nil {
		return errors.New("could not securely write worker credential")
	}
	if err := unix.Renameat2(dir, tmp, dir, id+".key", unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			_, err = readBrokerKey(dir, id, uid, gid)
			return err
		}
		return errors.New("worker credential publication unavailable")
	}
	if err = unix.Fsync(dir); err != nil {
		return errors.New("worker credential directory sync unavailable")
	}
	return nil
}
