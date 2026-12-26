//go:build linux

package realworker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestBrokerCredentialsIdempotentAndSeparate(t *testing.T) {
	parent := t.TempDir()
	uid, gid := uint32(os.Geteuid()), uint32(os.Getegid())
	dir, err := openCredentialDir(parent, uid, gid, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dir)
	a, b := strings.Repeat("A", 43), strings.Repeat("B", 43)
	if err = prepareBrokerKey(dir, a, uid, gid); err != nil {
		t.Fatal(err)
	}
	ka, err := readBrokerKey(dir, a, uid, gid)
	if err != nil || ValidateKey(ka) != nil {
		t.Fatal("first credential unavailable", err)
	}
	if err = prepareBrokerKey(dir, a, uid, gid); err != nil {
		t.Fatal(err)
	}
	again, err := readBrokerKey(dir, a, uid, gid)
	if err != nil || again != ka {
		t.Fatal("reservation changed its existing key")
	}
	if err = prepareBrokerKey(dir, b, uid, gid); err != nil {
		t.Fatal(err)
	}
	kb, err := readBrokerKey(dir, b, uid, gid)
	if err != nil || ValidateKey(kb) != nil || kb == ka {
		t.Fatal("worker keys are not isolated", err)
	}
	files, err := os.ReadDir(filepath.Join(parent, credentialDir))
	if err != nil || len(files) != 2 {
		t.Fatal("unexpected credential artifacts", err)
	}
}

func TestBrokerCredentialsRejectUnsafeFiles(t *testing.T) {
	parent := t.TempDir()
	uid, gid := uint32(os.Geteuid()), uint32(os.Getegid())
	dir, err := openCredentialDir(parent, uid, gid, true)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dir)
	id := strings.Repeat("A", 43)
	p := filepath.Join(parent, credentialDir, id+".key")
	for _, kind := range []string{"world-readable", "symlink", "hardlink", "oversize", "wrong-key", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			defer os.Remove(p)
			payload := []byte(strings.Repeat("ab", 32) + "\n")
			switch kind {
			case "symlink", "hardlink":
				other := filepath.Join(t.TempDir(), "secret")
				if err := os.WriteFile(other, payload, 0640); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(other, 0640); err != nil {
					t.Fatal(err)
				}
				if kind == "symlink" {
					err = os.Symlink(other, p)
				} else {
					err = os.Link(other, p)
				}
			case "fifo":
				err = unix.Mkfifo(p, 0640)
			default:
				if kind == "oversize" {
					payload = append(payload, 'x')
				}
				if kind == "wrong-key" {
					payload = []byte(strings.Repeat("zz", 32))
				}
				err = os.WriteFile(p, payload, 0640)
				if err == nil {
					mode := os.FileMode(0640)
					if kind == "world-readable" {
						mode = 0644
					}
					err = os.Chmod(p, mode)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := readBrokerKey(dir, id, uid, gid); err == nil {
				t.Fatal("unsafe credential accepted")
			}
			if err := prepareBrokerKey(dir, id, uid, gid); err == nil {
				t.Fatal("unsafe credential overwritten")
			}
		})
	}
	if _, err := readBrokerKey(dir, "../../unsafe", uid, gid); err == nil {
		t.Fatal("unsafe worker identity accepted")
	}
}

func TestBrokerCredentialDirectoryRejectsSymlinkAndWritableParent(t *testing.T) {
	parent := t.TempDir()
	uid, gid := uint32(os.Geteuid()), uint32(os.Getegid())
	target := t.TempDir()
	if err := os.Chmod(target, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(parent, credentialDir)); err != nil {
		t.Fatal(err)
	}
	if fd, err := openCredentialDir(parent, uid, gid, false); err == nil {
		unix.Close(fd)
		t.Fatal("symlink accepted")
	}
	if err := os.Remove(filepath.Join(parent, credentialDir)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0770); err != nil {
		t.Fatal(err)
	}
	if fd, err := openCredentialDir(parent, uid, gid, true); err == nil {
		unix.Close(fd)
		t.Fatal("writable parent accepted")
	}
}
