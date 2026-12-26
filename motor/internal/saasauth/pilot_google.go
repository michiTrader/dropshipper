package saasauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// Initial linking by operator-verified email is restricted to Gmail, for
// which Google is authoritative. No alias folding, no automatic public signup.
// A non-Gmail identity would need a separate authenticated enrollment flow.
var pilotGoogleEmail = regexp.MustCompile(`^[a-z0-9][a-z0-9.]{0,63}@gmail\.com$`)

func NewPilotGoogle(ctx context.Context, origin string, registry *tenancy.Registry, digest string, provider Provider, ownerEmail string, recoveryKey bool) (*Server, error) {
	email := strings.ToLower(strings.TrimSpace(ownerEmail))
	if provider == nil || !pilotGoogleEmail.MatchString(email) {
		return nil, errors.New("el piloto Google requiere una cuenta Gmail autorizada explícitamente")
	}
	fingerprint := sha256.Sum256([]byte("pilot-google-v1\x00" + digest + "\x00" + email + "\x00" + strconv.FormatBool(recoveryKey)))
	s, err := newPilot(ctx, origin, registry, digest, hex.EncodeToString(fingerprint[:]))
	if err != nil {
		return nil, err
	}
	s.provider = provider
	s.pending = map[string]pendingLogin{}
	s.pilot.googleEmail = email
	s.pilot.keyEnabled = recoveryKey
	return s, nil
}

// This is invoked only after Provider.Verify returns the verified identity.
func (s *Server) resolveGoogleLogin(ctx context.Context, identity Identity) (tenancy.User, error) {
	if s.pilot != nil {
		if strings.ToLower(strings.TrimSpace(identity.Email)) == s.pilot.googleEmail && s.pilot.googleEmail != "" {
			return s.registry.ResolvePilotGoogleIdentity(ctx, s.pilot.owner.ID, identity.Subject, identity.Email)
		}
		if s.privateTeams {
			return s.registry.ResolveInvitedGoogle(ctx, identity.Subject, identity.Email, identity.Name)
		}
		return tenancy.User{}, tenancy.ErrNotFound
	}
	u, err := s.registry.ResolveGoogleIdentity(ctx, identity.Subject, identity.Email, identity.Name)
	if err != nil {
		return tenancy.User{}, err
	}
	pilot, err := s.registry.IsPilotOwner(ctx, u.ID)
	if err != nil {
		return tenancy.User{}, err
	}
	team, err := s.registry.TeamUser(ctx, u.ID)
	if err != nil {
		return tenancy.User{}, err
	}
	if pilot || team {
		return tenancy.User{}, tenancy.ErrNotFound
	}
	return u, nil
}
