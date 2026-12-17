package saasweb

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

type fakeSession struct {
	events   chan Event
	closed   chan struct{}
	once     sync.Once
	closeErr error
}

func (s *fakeSession) Events() <-chan Event { return s.events }
func (s *fakeSession) Close() error {
	s.once.Do(func() { close(s.closed) })
	return s.closeErr
}

type fakeProvider struct{ sessions chan *fakeSession }

func (p *fakeProvider) Start(ctx context.Context) (Session, error) {
	s := &fakeSession{events: make(chan Event, 8), closed: make(chan struct{})}
	select {
	case p.sessions <- s:
		return s, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type fixture struct {
	dbPath       string
	reg          *tenancy.Registry
	service      *Service
	provider     *fakeProvider
	ctx          context.Context
	a, b         tenancy.User
	w1, w2       tenancy.Workspace
	first, other tenancy.WhatsAppConnection
}

func setup(t *testing.T) fixture {
	t.Helper()
	f := fixture{ctx: context.Background()}
	var err error
	f.dbPath = filepath.Join(t.TempDir(), "registry.db")
	f.reg, err = tenancy.Open(f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.reg.Close() })
	user := func(id string) tenancy.User {
		u, err := f.reg.ResolveGoogleIdentity(f.ctx, id, id+"@example.test", id)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	f.a, f.b = user("a"), user("b")
	workspace := func(u tenancy.User, n string) tenancy.Workspace {
		w, err := f.reg.CreateWorkspace(f.ctx, u.ID, n, "mixed", "COP")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	f.w1, f.w2 = workspace(f.a, "Uno"), workspace(f.b, "Dos")
	conn := func(u tenancy.User, w tenancy.Workspace, phone, channel string) tenancy.WhatsAppConnection {
		c, err := f.reg.SaveWhatsAppConnection(f.ctx, u.ID, w.ID, "", tenancy.WhatsAppConnectionInput{Name: "Demo", Phone: phone, Channel: channel})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	f.first = conn(f.a, f.w1, "+12025550101", "web")
	f.other = conn(f.b, f.w2, "+12025550102", "web")
	f.provider = &fakeProvider{sessions: make(chan *fakeSession, 8)}
	f.service, err = New(f.reg, f.provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.service.Close)
	return f
}

func nextSession(t *testing.T, p *fakeProvider) *fakeSession {
	t.Helper()
	select {
	case s := <-p.sessions:
		return s
	case <-time.After(3 * time.Second):
		t.Fatal("provider did not start")
		return nil
	}
}

func waitClosed(t *testing.T, s *fakeSession) {
	t.Helper()
	select {
	case <-s.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("provider not closed")
	}
}
func waitStatus(t *testing.T, f fixture, u tenancy.User, w tenancy.Workspace, c tenancy.WhatsAppConnection, state string) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got, err := f.service.Status(f.ctx, u.ID, w.ID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State == state {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("state=%s expected=%s", got.State, state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPairingIsolationAndExpiry(t *testing.T) {
	f := setup(t)
	if _, err := f.service.Start(f.ctx, f.b.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrNotFound) {
		t.Fatalf("outsider start %v", err)
	}
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.other.ID); !errors.Is(err, tenancy.ErrNotFound) {
		t.Fatalf("cross-connection %v", err)
	}
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	s1 := nextSession(t, f.provider)
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Start(f.ctx, f.b.ID, f.w2.ID, f.other.ID); err != nil {
		t.Fatal(err)
	}
	s2 := nextSession(t, f.provider)
	if s1 == s2 {
		t.Fatal("shared session")
	}
	s1.events <- Event{Kind: EventQR, Code: "synthetic-qr-A", TTL: time.Second}
	s2.events <- Event{Kind: EventQR, Code: "synthetic-qr-B", TTL: time.Minute}
	a := waitStatus(t, f, f.a, f.w1, f.first, StateWaitingQR)
	b := waitStatus(t, f, f.b, f.w2, f.other, StateWaitingQR)
	if !strings.HasPrefix(a.QR, "data:image/png;base64,") || a.QR == b.QR || strings.Contains(a.QR, "synthetic-qr") {
		t.Fatal("wrong QR payload")
	}
	if _, err := f.service.Status(f.ctx, f.b.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrNotFound) {
		t.Fatalf("outsider status %v", err)
	}
	if err := f.service.Cancel(f.ctx, f.b.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrNotFound) {
		t.Fatalf("outsider cancel %v", err)
	}
	if got := waitStatus(t, f, f.a, f.w1, f.first, StateStarting); got.QR != "" {
		t.Fatal("expired QR leaked")
	}
	if got := waitStatus(t, f, f.b, f.w2, f.other, StateWaitingQR); got.QR != b.QR {
		t.Fatal("other workspace affected")
	}
	select {
	case extra := <-f.provider.sessions:
		extra.Close()
		t.Fatal("idempotent Start spawned new provider")
	default:
	}
	if err := f.service.Cancel(f.ctx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, s1)
	if got := waitStatus(t, f, f.a, f.w1, f.first, StateCancelled); got.QR != "" {
		t.Fatal("cancelled QR leaked")
	}
	s2.events <- Event{Kind: EventScanned}
	if got := waitStatus(t, f, f.b, f.w2, f.other, StateScanned); got.QR != "" {
		t.Fatal("scanned QR leaked")
	}
	s2.events <- Event{Kind: EventVerified, Phone: f.other.Phone}
	waitClosed(t, s2)
	if got := waitStatus(t, f, f.b, f.w2, f.other, StateVerified); got.QR != "" {
		t.Fatal("verified QR leaked")
	}
	c, err := f.reg.GetWhatsAppConnection(f.ctx, f.b.ID, f.w2.ID, f.other.ID)
	if err != nil || c.Status != "pending" {
		t.Fatalf("transient verification promoted registry state: %+v %v", c, err)
	}
}

func TestPairingMismatchDisableAndClose(t *testing.T) {
	f := setup(t)
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	s1 := nextSession(t, f.provider)
	s1.events <- Event{Kind: EventVerified, Phone: f.other.Phone}
	waitClosed(t, s1)
	waitStatus(t, f, f.a, f.w1, f.first, StateMismatch)
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	s2 := nextSession(t, f.provider)
	s2.events <- Event{Kind: EventQR, Code: "synthetic-qr", TTL: time.Minute}
	waitStatus(t, f, f.a, f.w1, f.first, StateWaitingQR)
	if err := f.reg.DisableWhatsAppConnection(f.ctx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	// No Stop hook here: the controller must independently notice revocation.
	waitClosed(t, s2)
	if _, err := f.service.Status(f.ctx, f.a.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrOperationInvalid) {
		t.Fatalf("disabled status %v", err)
	}
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrOperationInvalid) {
		t.Fatalf("disabled start %v", err)
	}
	cloud, err := f.reg.SaveWhatsAppConnection(f.ctx, f.a.ID, f.w1.ID, "", tenancy.WhatsAppConnectionInput{Name: "API", Phone: "+12025550103", Channel: "cloud_api"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, cloud.ID); !errors.Is(err, tenancy.ErrOperationInvalid) {
		t.Fatalf("cloud start %v", err)
	}
	if _, err := f.service.Start(f.ctx, f.b.ID, f.w2.ID, f.other.ID); err != nil {
		t.Fatal(err)
	}
	s3 := nextSession(t, f.provider)
	f.service.Close()
	waitClosed(t, s3)
	if _, err := f.service.Start(f.ctx, f.b.ID, f.w2.ID, f.other.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("closed start %v", err)
	}
}

func TestPairingRequiresExplicitProvider(t *testing.T) {
	if _, err := New(nil, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestPairingMemberAndFailedCleanup(t *testing.T) {
	f := setup(t)
	db, err := sql.Open("sqlite", f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO memberships VALUES(?,?,?,?)", f.w1.ID, f.b.ID, "member", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Start(f.ctx, f.b.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrCatalogForbidden) {
		t.Fatalf("member started: %v", err)
	}
	if _, err := f.service.Status(f.ctx, f.b.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrCatalogForbidden) {
		t.Fatalf("member status: %v", err)
	}
	if err := f.service.Cancel(f.ctx, f.b.ID, f.w1.ID, f.first.ID); !errors.Is(err, tenancy.ErrCatalogForbidden) {
		t.Fatalf("member cancel: %v", err)
	}
	requestCtx, cancel := context.WithCancel(f.ctx)
	if _, err := f.service.Start(requestCtx, f.a.ID, f.w1.ID, f.first.ID); err != nil {
		t.Fatal(err)
	}
	cancel()
	s := nextSession(t, f.provider)
	s.closeErr = errors.New("mock provider failure")
	s.events <- Event{Kind: EventQR, Code: "valid fake qr", TTL: time.Minute}
	waitStatus(t, f, f.a, f.w1, f.first, StateWaitingQR)
	s.events <- Event{Kind: EventVerified, Phone: f.first.Phone}
	waitStatus(t, f, f.a, f.w1, f.first, StateFailed)
	if _, err := f.service.Start(f.ctx, f.a.ID, f.w1.ID, f.first.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("retry after uncertain cleanup: %v", err)
	}
}
