package saasauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

type pilotLogin struct {
	owner       tenancy.User
	googleEmail string
	keyEnabled  bool
	verifier    [sha256.Size]byte
	mu          sync.Mutex
	window      time.Time
	failures    int
}

func hex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// NewPilot accepts ONLY the SHA-256 digest of a 256-bit random hex access
// key. It does not support user-chosen passwords, public signups, or Google.
func NewPilot(ctx context.Context, origin string, registry *tenancy.Registry, verifier string) (*Server, error) {
	return newPilot(ctx, origin, registry, verifier, "")
}

func newPilot(ctx context.Context, origin string, registry *tenancy.Registry, verifier, fingerprint string) (*Server, error) {
	if err := ValidateOrigin(origin); err != nil {
		return nil, err
	}
	if registry == nil || !hex64(verifier) {
		return nil, errors.New("configuración de acceso privado inválida")
	}
	decoded, err := hex.DecodeString(verifier)
	if err != nil {
		return nil, errors.New("configuración de acceso privado inválida")
	}
	owner, err := registry.PreparePilotOwnerForAuth(ctx, fingerprint)
	if err != nil {
		return nil, err
	}
	p := &pilotLogin{owner: owner, keyEnabled: true}
	copy(p.verifier[:], decoded)
	clear(decoded)
	return &Server{origin: origin, registry: registry, pilot: p}, nil
}
func (s *Server) authMethod(w http.ResponseWriter, r *http.Request) {
	method := "google"
	if s.pilot != nil {
		switch {
		case s.provider != nil && s.pilot.keyEnabled:
			method = "google_pilot"
		case s.provider != nil:
			method = "google"
		default:
			method = "pilot"
		}
	}
	sendJSON(w, 200, map[string]any{"metodo": method, "equipo": s.privateTeams})
}
func (p *pilotLogin) failure() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if now.Sub(p.window) >= time.Minute {
		p.window = now
		p.failures = 0
	}
	if p.failures < 20 {
		p.failures++
		return false
	}
	return true
}
func (s *Server) loginPilot(w http.ResponseWriter, r *http.Request) {
	if s.pilot == nil || !s.pilot.keyEnabled {
		fail(w, 404, "método no habilitado")
		return
	}
	var input struct {
		Key string `json:"clave"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "solicitud inválida")
		return
	}
	digest := sha256.Sum256([]byte(input.Key))
	matched := subtle.ConstantTimeCompare(digest[:], s.pilot.verifier[:]) == 1
	if !matched || !hex64(input.Key) {
		if s.pilot.failure() {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "demasiados intentos")
			return
		}
		fail(w, 401, "clave inválida")
		return
	}
	// An invalid-attempt flood cannot lock out the valid high-entropy key.
	if old, err := r.Cookie(sessionCookie); err == nil {
		if err = s.registry.RevokeSession(r.Context(), old.Value); err != nil {
			fail(w, 500, "no se pudo renovar sesión")
			return
		}
	}
	secret, err := s.registry.IssueSession(r.Context(), s.pilot.owner.ID, sessionLife)
	if err != nil {
		fail(w, 500, "no se pudo crear sesión")
		return
	}
	setCookie(w, sessionCookie, secret, sessionLife)
	sendJSON(w, 200, s.pilot.owner)
}
