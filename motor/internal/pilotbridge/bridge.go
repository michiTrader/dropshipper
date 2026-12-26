// Package pilotbridge defines the dedicated local single-owner pilot handshake.
// It must never be used for a general multi-tenant reverse proxy.
package pilotbridge

import (
	"encoding/hex"
	"errors"
	"strings"
)

const (
	Path       = "/api/acceso/desde-saas"
	KeyHeader  = "X-Dropshipper-Private-Bridge"
	CookieName = "ds_panel_session"
)

func ValidateKey(key string) error {
	if len(key) != 64 || strings.ToLower(key) != key {
		return errors.New("clave de enlace privado inválida")
	}
	b, err := hex.DecodeString(key)
	if err != nil || len(b) != 32 {
		return errors.New("clave de enlace privado inválida")
	}
	return nil
}
