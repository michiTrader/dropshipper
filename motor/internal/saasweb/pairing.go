// Package saasweb isolates temporary QR pairing attempts by business and
// connection. It deliberately does not establish a persistent device session
// or accept/send messages. A production provider must not be configured until
// encrypted device storage and atomic verified-phone ownership are implemented.
package saasweb

import (
	"context"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	StateUnlinked  = "sin_vincular"
	StateStarting  = "iniciando"
	StateWaitingQR = "esperando_qr"
	StateScanned   = "escaneado"
	StateVerified  = "verificado_sin_sesion"
	StateMismatch  = "numero_no_coincide"
	StateExpired   = "caducado"
	StateCancelled = "cancelado"
	StateFailed    = "error"

	EventQR       = "qr"
	EventScanned  = "scanned"
	EventVerified = "verified"
	EventFailed   = "failed"

	// A QR can be replaced by the trusted provider, but attempts have a
	// hard deadline and their terminal status is retained only briefly.
	attemptTTL      = 3 * time.Minute
	qrTTL           = time.Minute
	terminalTTL     = 5 * time.Minute
	policyPoll      = time.Second
	maxAttempts     = 128
	maxUserAttempts = 4
)

var (
	ErrUnavailable = errors.New("vinculación Web no disponible")
	ErrBusy        = errors.New("límite de intentos de vinculación alcanzado")
)

type Status struct {
	State     string `json:"estado"`
	QR        string `json:"qr,omitempty"` // PNG data URL; never the original code
	ExpiresAt int64  `json:"expira_en,omitempty"`
}

// Event may only be supplied by the trusted adapter, never the HTTP client.
// EventVerified must contain the authenticated canonical international phone,
// not an unverified user input. Even verification does not imply a link exists.
type Event struct {
	Kind  string
	Code  string
	TTL   time.Duration
	Phone string
}

// Provider creates one independent transient session for each call, honoring
// ctx cancellation/deadline; it must never restore/share a previous device.
// This is an internal seam for a future authorized adapter, not an HTTP API.
// There is intentionally no live provider included or enabled.
type Provider interface {
	Start(ctx context.Context) (Session, error)
}

type Session interface {
	Events() <-chan Event
	// Close must be bounded, disconnect, revoke any transient linked device
	// if acquired, discard its credentials, and stop all provider workers.
	Close() error
}

type key struct{ workspace, connection string }
type attempt struct {
	owner, phone  string
	state         string
	qr            string
	deadline      time.Time
	qrExpiry      time.Time
	terminalAt    time.Time
	cancel        context.CancelFunc
	done          bool
	finishing     bool
	cleanupFailed bool
}

type Service struct {
	reg      *tenancy.Registry
	provider Provider
	mu       sync.Mutex
	attempts map[key]*attempt
	closed   bool
	wg       sync.WaitGroup
}

func New(reg *tenancy.Registry, provider Provider) (*Service, error) {
	if reg == nil || provider == nil {
		return nil, ErrUnavailable
	}
	return &Service{reg: reg, provider: provider, attempts: make(map[key]*attempt)}, nil
}

func (s *Service) authorize(ctx context.Context, userID, workspaceID, connectionID string) (tenancy.WhatsAppConnection, error) {
	w, err := s.reg.Workspace(ctx, userID, workspaceID)
	if err != nil {
		return tenancy.WhatsAppConnection{}, err
	}
	if w.Role != "owner" {
		return tenancy.WhatsAppConnection{}, tenancy.ErrCatalogForbidden
	}
	c, err := s.reg.GetWhatsAppConnection(ctx, userID, workspaceID, connectionID)
	if err != nil {
		return c, err
	}
	if c.Channel != "web" || c.Status != "pending" {
		return c, tenancy.ErrOperationInvalid
	}
	return c, nil
}

func active(state string) bool {
	return state == StateStarting || state == StateWaitingQR || state == StateScanned
}

func (a *attempt) status(now time.Time) Status {
	if !active(a.state) {
		return Status{State: a.state}
	}
	if !now.Before(a.deadline) {
		return Status{State: StateExpired}
	}
	out := Status{State: a.state, ExpiresAt: a.deadline.Unix()}
	if !a.finishing && a.state == StateWaitingQR && now.Before(a.qrExpiry) {
		out.QR = a.qr
		out.ExpiresAt = a.qrExpiry.Unix()
	} else if a.state == StateWaitingQR {
		// A provider may issue a replacement; never reveal the old QR again.
		out.State = StateStarting
	}
	return out
}

func (s *Service) prune(now time.Time) {
	for k, a := range s.attempts {
		if a.done && !a.cleanupFailed && !a.terminalAt.IsZero() && now.Sub(a.terminalAt) >= terminalTTL {
			delete(s.attempts, k)
		}
	}
}

// Start authorizes against current registry metadata and creates an attempt
// unrelated to the HTTP request lifetime. Repeating Start while it is active
// is idempotent. A cancelled provider must finish cleanup before retry.
func (s *Service) Start(ctx context.Context, userID, workspaceID, connectionID string) (Status, error) {
	c, err := s.authorize(ctx, userID, workspaceID, connectionID)
	if err != nil {
		return Status{}, err
	}
	k := key{workspaceID, connectionID}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.prune(now)
	if s.closed {
		return Status{}, ErrUnavailable
	}
	if old := s.attempts[k]; old != nil && old.cleanupFailed {
		return Status{}, ErrUnavailable
	}
	if old := s.attempts[k]; old != nil && !old.done {
		if old.owner != userID {
			return Status{}, ErrBusy
		}
		if !old.finishing && active(old.state) && now.Before(old.deadline) {
			return old.status(now), nil
		}
		return Status{}, ErrBusy
	}
	running := 0
	for _, a := range s.attempts {
		if a.owner == userID && !a.done {
			running++
		}
	}
	if running >= maxUserAttempts || (s.attempts[k] == nil && len(s.attempts) >= maxAttempts) {
		return Status{}, ErrBusy
	}
	deadline := now.Add(attemptTTL)
	runCtx, cancel := context.WithDeadline(context.Background(), deadline)
	a := &attempt{owner: userID, phone: c.Phone, state: StateStarting, deadline: deadline, cancel: cancel}
	s.attempts[k] = a
	s.wg.Add(1)
	go s.run(runCtx, k, a)
	return a.status(now), nil
}

func (s *Service) Status(ctx context.Context, userID, workspaceID, connectionID string) (Status, error) {
	_, err := s.authorize(ctx, userID, workspaceID, connectionID)
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Status{}, ErrUnavailable
	}
	now := time.Now()
	s.prune(now)
	a := s.attempts[key{workspaceID, connectionID}]
	if a == nil || a.owner != userID {
		return Status{State: StateUnlinked}, nil
	}
	return a.status(now), nil
}

func (s *Service) Cancel(ctx context.Context, userID, workspaceID, connectionID string) error {
	if _, err := s.authorize(ctx, userID, workspaceID, connectionID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrUnavailable
	}
	a := s.attempts[key{workspaceID, connectionID}]
	if a != nil && a.owner == userID {
		s.cancelLocked(a)
	}
	return nil
}

// Stop is a trusted server-side cleanup hook, e.g. after disabling the
// registry connection. It has no browser route and requires an exact key.
func (s *Service) Stop(workspaceID, connectionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.attempts[key{workspaceID, connectionID}]; a != nil {
		s.cancelLocked(a)
	}
}

func (s *Service) cancelLocked(a *attempt) {
	if !a.done && active(a.state) {
		a.state = StateCancelled
		a.qr = ""
		a.qrExpiry = time.Time{}
		a.cancel()
	}
}

// Close cancels all provider attempts and waits for adapter cleanup; adapters
// are required to honor contexts and have a bounded Close.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, a := range s.attempts {
		s.cancelLocked(a)
	}
	s.mu.Unlock()
	s.wg.Wait()
	s.mu.Lock()
	clear(s.attempts)
	s.mu.Unlock()
}

func (s *Service) stillAuthorized(ctx context.Context, k key, a *attempt) bool {
	c, err := s.authorize(ctx, a.owner, k.workspace, k.connection)
	return err == nil && c.Phone == a.phone
}

func (s *Service) run(ctx context.Context, k key, a *attempt) {
	defer s.wg.Done()
	defer a.cancel()
	// Do not call provider if the connection was disabled before scheduling.
	if !s.stillAuthorized(ctx, k, a) {
		s.finish(a, StateCancelled, nil)
		return
	}
	session, err := s.provider.Start(ctx)
	if err != nil || session == nil {
		s.finish(a, StateFailed, session)
		return
	}
	events := session.Events()
	if events == nil {
		s.finish(a, StateFailed, session)
		return
	}
	tick := time.NewTicker(policyPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			state := StateCancelled
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				state = StateExpired
			}
			s.finish(a, state, session)
			return
		case <-tick.C:
			if !s.stillAuthorized(ctx, k, a) {
				s.finish(a, StateCancelled, session)
				return
			}
			s.mu.Lock()
			if !a.qrExpiry.IsZero() && !time.Now().Before(a.qrExpiry) {
				a.qr = ""
				a.qrExpiry = time.Time{}
			}
			s.mu.Unlock()
		case e, ok := <-events:
			if !ok {
				s.finish(a, StateFailed, session)
				return
			}
			if ctx.Err() != nil || !s.stillAuthorized(ctx, k, a) {
				s.finish(a, StateCancelled, session)
				return
			}
			switch e.Kind {
			case EventQR:
				if e.Code == "" || len(e.Code) > 2048 || e.TTL <= 0 {
					s.finish(a, StateFailed, session)
					return
				}
				png, err := qrcode.Encode(e.Code, qrcode.Medium, 288)
				if err != nil {
					s.finish(a, StateFailed, session)
					return
				}
				s.mu.Lock()
				if active(a.state) && a.state != StateScanned && ctx.Err() == nil {
					expiry := time.Now().Add(min(e.TTL, qrTTL))
					if expiry.After(a.deadline) {
						expiry = a.deadline
					}
					a.state = StateWaitingQR
					a.qr = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
					a.qrExpiry = expiry
				}
				s.mu.Unlock()
			case EventScanned:
				s.mu.Lock()
				if active(a.state) && ctx.Err() == nil {
					a.state = StateScanned
					a.qr = ""
					a.qrExpiry = time.Time{}
				}
				s.mu.Unlock()
			case EventVerified:
				state := StateMismatch
				if e.Phone == a.phone {
					state = StateVerified
				}
				s.finish(a, state, session)
				return
			default:
				s.finish(a, StateFailed, session)
				return
			}
		}
	}
}

func (s *Service) finish(a *attempt, state string, session Session) {
	// Invalidate QR before external cleanup; do not report a successful
	// verification until the transient adapter has released its device.
	s.mu.Lock()
	a.qr = ""
	a.qrExpiry = time.Time{}
	a.finishing = true
	s.mu.Unlock()
	cleanupFailed := session != nil && session.Close() != nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if cleanupFailed {
		a.cleanupFailed = true
		a.state = StateFailed
	} else if a.state != StateCancelled {
		if state == StateVerified && time.Now().After(a.deadline) {
			a.state = StateExpired
		} else {
			a.state = state
		}
	}
	a.terminalAt = time.Now()
	a.done = true
}
