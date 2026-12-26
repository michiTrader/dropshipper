package saasauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestMotorOverviewRoutesIsolatedStores(t *testing.T) {
	ctx := t.Context()
	registryPath := filepath.Join(t.TempDir(), "registry.db")
	reg, err := tenancy.Open(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := reg.ResolveGoogleIdentity(ctx, "test-owner", "owner@example.test", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.ResolveGoogleIdentity(ctx, "test-other", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}
	workspace := func(u tenancy.User, n string) tenancy.Workspace {
		t.Helper()
		w, e := reg.CreateWorkspace(ctx, u.ID, n, "products", "COP")
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	a, b, empty, foreign := workspace(owner, "Alpha"), workspace(owner, "Beta"), workspace(owner, "Empty"), workspace(other, "Foreign")
	reserve := func(w tenancy.Workspace) string {
		t.Helper()
		id, e := reg.ReserveTestMotor(ctx, w.ID)
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	idA, idB, idForeign := reserve(a), reserve(b), reserve(foreign)
	if idA == idB || idA == idForeign || idB == idForeign || reserve(a) != idA {
		t.Fatal("worker reservations unstable or shared")
	}
	if _, err := reg.ReserveTestMotor(ctx, "missing"); !errors.Is(err, tenancy.ErrNotFound) {
		t.Fatal("reserved missing workspace", err)
	}
	token, err := reg.IssueSession(ctx, owner.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	foreignToken, err := reg.IssueSession(ctx, other.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = tenancy.Open(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if reserve(a) != idA || reserve(b) != idB {
		t.Fatal("reservation lost after registry reopen")
	}

	makeStore := func(count int) *store.Store {
		t.Helper()
		st, e := store.Open(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { st.Close() })
		for i := 0; i < count; i++ {
			phone := "synthetic-" + strings.Repeat("a", i+1)
			if _, e = st.EnsureContact(ctx, phone, "Private synthetic name", true); e != nil {
				t.Fatal(e)
			}
			if _, e = st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "Private synthetic body"}); e != nil {
				t.Fatal(e)
			}
		}
		return st
	}
	stA, stB := makeStore(1), makeStore(3)
	const origin = "https://saas.example.test"
	s, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	callsA, callsB := 0, 0
	readers := map[string]TestMotorReader{
		idA: func(ctx context.Context) (store.TestMotorOverview, error) {
			callsA++
			return stA.ReadTestMotorOverview(ctx)
		},
		idB: func(ctx context.Context) (store.TestMotorOverview, error) {
			callsB++
			return stB.ReadTestMotorOverview(ctx)
		},
	}
	if err = s.ConfigureTestMotorReaders(readers); err != nil {
		t.Fatal(err)
	}
	// Caller mutation must not redirect a registered reader.
	readers[idA] = readers[idB]
	h := s.Handler()
	request := func(method, path, secret string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, nil)
		req.Header.Set("Origin", origin)
		if secret != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, status, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response can be cached")
		}
		for _, forbidden := range []string{idA, idB, idForeign, "Private synthetic", "synthetic-"} {
			if strings.Contains(w.Body.String(), forbidden) {
				t.Fatal("internal ID or private data leaked")
			}
		}
		return w
	}
	path := func(w tenancy.Workspace) string { return "/api/workspaces/" + w.ID + "/motor/overview" }
	request("GET", path(a), "", 401)
	request("GET", path(a), foreignToken, 404)
	request("GET", path(foreign), token, 404)
	request("GET", path(a)+"?worker="+idB, token, 400)
	request("POST", path(a), token, 405)
	request("GET", path(foreign), foreignToken, 503)
	if w := request("GET", path(empty), token, 200); !strings.Contains(w.Body.String(), "sin_asignar") {
		t.Fatal("unbound workspace not marked")
	}
	if callsA != 0 || callsB != 0 {
		t.Fatal("denied requests reached a worker")
	}
	for _, pair := range []struct {
		w     tenancy.Workspace
		count int64
	}{{a, 1}, {b, 3}, {a, 1}} {
		var result struct {
			State    string                  `json:"estado"`
			Overview store.TestMotorOverview `json:"resumen"`
		}
		w := request("GET", path(pair.w), token, 200)
		if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.State != "prueba" || result.Overview.Contacts != pair.count || result.Overview.Messages != pair.count {
			t.Fatalf("wrong worker response: %s", w.Body)
		}
	}
	if callsA != 2 || callsB != 1 {
		t.Fatal("incorrect dispatch count")
	}
	if err = reg.RevokeSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	request("GET", path(a), token, 401)
}
