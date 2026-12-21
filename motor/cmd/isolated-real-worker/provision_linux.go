//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

const registryPath = "/var/lib/dropshipper-auth/registry.db"

func brokerAccount() (uint32, uint32, error) {
	u, err := user.Lookup("dropshipper-auth")
	if err != nil {
		return 0, 0, errors.New("cuenta SaaS no disponible")
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil || uid == 0 || gid == 0 {
		return 0, 0, errors.New("identidad SaaS inválida")
	}
	return uint32(uid), uint32(gid), nil
}

func openBrokerRegistry() (*tenancy.Registry, error) {
	uid, gid, err := brokerAccount()
	if err != nil || os.Geteuid() != int(uid) || os.Getegid() != int(gid) {
		return nil, errors.New("el registro se opera solo con la identidad SaaS no root")
	}
	// No root reads/writes the live SQLite files. Refuse unrelated paths,
	// unsafe modes and symlinked registry or state directory.
	d, err := os.Lstat(filepath.Dir(registryPath))
	if err != nil || !d.IsDir() || d.Mode().Perm() != 0700 || d.Sys().(*syscall.Stat_t).Uid != uid {
		return nil, errors.New("directorio de registro SaaS no disponible")
	}
	f, err := os.Lstat(registryPath)
	if err != nil || !f.Mode().IsRegular() || f.Mode().Perm() != 0600 ||
		f.Sys().(*syscall.Stat_t).Uid != uid || f.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, errors.New("registro SaaS no disponible")
	}
	return tenancy.Open(registryPath)
}

func reserveBinding(ctx context.Context, reg *tenancy.Registry, owner, workspace, legacy string) (string, error) {
	if owner == "" || workspace == "" || legacy == "" || legacy == workspace {
		return "", errors.New("se requiere propietario y negocio distinto del legado; identifica el negocio legado desde la configuración del servidor")
	}
	return reg.ReserveRealMotorForOwner(ctx, owner, workspace)
}

// Administrative commands only. Never exposed over a handler or executed from
// a browser-created workspace. prepare-key verifies the binding as the broker
// user before root writes the credential; it never opens the DB as root.
func provision(args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch {
	case len(args) == 3 && args[0] == "reserve":
		reg, err := openBrokerRegistry()
		if err != nil {
			return err
		}
		defer reg.Close()
		id, err := reserveBinding(ctx, reg, args[1], args[2], os.Getenv("SAAS_LEGACY_WORKSPACE"))
		if err != nil {
			return err
		}
		fmt.Println(id) // opaque worker ID only; never a key
		return nil
	case len(args) == 2 && args[0] == "check-reserved":
		if !realworker.ValidReservationID(args[1]) {
			return errors.New("identificador de reserva inválido")
		}
		reg, err := openBrokerRegistry()
		if err != nil {
			return err
		}
		defer reg.Close()
		ok, err := reg.IsRealMotorReserved(ctx, args[1])
		if err != nil || !ok {
			return errors.New("reserva sin propietario autorizado")
		}
		return nil
	case len(args) == 2 && args[0] == "prepare-key":
		if os.Geteuid() != 0 || !realworker.ValidReservationID(args[1]) {
			return errors.New("administrador y reserva válida requeridos")
		}
		uid, gid, err := brokerAccount()
		if err != nil {
			return err
		}
		// Re-execute the currently running binary, not a path supplied by
		// the caller. Drop all privileges before inspecting the registry.
		cmd := exec.CommandContext(ctx, "/proc/self/exe", "check-reserved", args[1])
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid, Groups: []uint32{gid}}}
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		if err = cmd.Run(); err != nil {
			return errors.New("no se confirmó la reserva; no se creó ninguna clave")
		}
		return realworker.PrepareBrokerCredential(args[1])
	default:
		return errors.New("comando local inválido")
	}
}
