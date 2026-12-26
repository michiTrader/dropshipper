package saasauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestRealMotorOverviewOwnerIsolation(t *testing.T) {
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "registry.db")
	reg, err := tenancy.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { reg.Close() }()
	owner, err := reg.ResolveGoogleIdentity(ctx, "real-owner", "owner@example.test", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.ResolveGoogleIdentity(ctx, "real-other", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}
	workspace := func(n string) tenancy.Workspace {
		t.Helper()
		w, e := reg.CreateWorkspace(ctx, owner.ID, n, "products", "COP")
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	a, b, c := workspace("Alpha"), workspace("Beta"), workspace("Reserved")
	reserve := func(w tenancy.Workspace) string {
		t.Helper()
		id, e := reg.ReserveRealMotorForOwner(ctx, owner.ID, w.ID)
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	idA, idB, idC := reserve(a), reserve(b), reserve(c)
	if idA == idB || idA == idC || idB == idC || reserve(a) != idA {
		t.Fatal("reservation not isolated")
	}
	if _, e := reg.ReserveRealMotorForOwner(ctx, other.ID, a.ID); !errors.Is(e, tenancy.ErrNotFound) {
		t.Fatal("foreign reservation", e)
	}
	if e := reg.Close(); e != nil {
		t.Fatal(e)
	}
	reg, err = tenancy.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if reserve(a) != idA {
		t.Fatal("reservation lost")
	}
	token, e := reg.IssueSession(ctx, owner.ID, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	foreignToken, e := reg.IssueSession(ctx, other.ID, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	const origin = "https://saas.example.test"
	s, e := New(origin, reg, &mockProvider{})
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	readers := map[string]RealMotorReader{
		idA: func(context.Context) (realworker.Snapshot, error) {
			calls++
			return realworker.Snapshot{Worker: idA, Stats: store.Stats{ChatsToday: 7, SalesToday: 123456}}, nil
		},
		idB: func(context.Context) (realworker.Snapshot, error) {
			return realworker.Snapshot{Worker: idA, Stats: store.Stats{ChatsToday: 999}}, nil
		},
	}
	if e = s.ConfigureRealMotorReaders(readers); e != nil {
		t.Fatal(e)
	}
	readers[idA] = readers[idB]
	h := s.Handler()
	req := func(w tenancy.Workspace, query, secret string, code int, contains string) {
		t.Helper()
		r := httptest.NewRequest("GET", origin+"/api/workspaces/"+w.ID+"/motor/overview"+query, nil)
		if secret != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, r)
		body := res.Body.String()
		if res.Code != code || !strings.Contains(body, contains) {
			t.Fatalf("code=%d body=%s", res.Code, body)
		}
		for _, v := range []string{idA, idB, idC, "123456", "999"} {
			if strings.Contains(body, v) {
				t.Fatal("private worker data leaked")
			}
		}
	}
	req(a, "", "", 401, "")
	req(a, "", foreignToken, 404, "")
	req(a, "?worker=other", token, 400, "")
	req(c, "", token, 200, "motor_aislado_reservado")
	req(b, "", token, 200, "motor_aislado_no_disponible")
	if calls != 0 {
		t.Fatal("unauthorized dispatch")
	}
	req(a, "", token, 200, `"chats_hoy":7`)
	if calls != 1 {
		t.Fatal("wrong dispatch")
	}
}
