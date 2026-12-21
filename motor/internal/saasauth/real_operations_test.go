package saasauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/realworker"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestRealOperationsOwnerAndWorkerIsolation(t *testing.T) {
	ctx := t.Context()
	reg, e := tenancy.Open(filepath.Join(t.TempDir(), "reg.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer reg.Close()
	owner, e := reg.ResolveGoogleIdentity(ctx, "owner", "owner@example.test", "Owner")
	if e != nil {
		t.Fatal(e)
	}
	other, e := reg.ResolveGoogleIdentity(ctx, "other", "other@example.test", "Other")
	if e != nil {
		t.Fatal(e)
	}
	a, e := reg.CreateWorkspace(ctx, owner.ID, "A", "products", "COP")
	if e != nil {
		t.Fatal(e)
	}
	b, e := reg.CreateWorkspace(ctx, owner.ID, "B", "products", "COP")
	if e != nil {
		t.Fatal(e)
	}
	idA, e := reg.ReserveRealMotorForOwner(ctx, owner.ID, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	idB, e := reg.ReserveRealMotorForOwner(ctx, owner.ID, b.ID)
	if e != nil {
		t.Fatal(e)
	}
	token, e := reg.IssueSession(ctx, owner.ID, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	foreign, e := reg.IssueSession(ctx, other.ID, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	origin := "https://saas.example.test"
	s, e := New(origin, reg, &mockProvider{})
	if e != nil {
		t.Fatal(e)
	}
	writes := 0
	op := func(id, label string) RealMotorOperations {
		return RealMotorOperations{
			Catalog: func(context.Context, int) (realworker.CatalogSnapshot, error) {
				return realworker.CatalogSnapshot{Worker: id, Products: []realworker.CatalogProduct{{SKU: "sku", Name: label}}}, nil
			},
			Contacts: func(context.Context, int, bool) (realworker.ContactsSnapshot, error) {
				return realworker.ContactsSnapshot{Worker: id, Contacts: []realworker.ContactPreview{{Phone: "555", Name: label}}}, nil
			},
			Conversation: func(_ context.Context, p string, before int64) (realworker.ConversationSnapshot, error) {
				return realworker.ConversationSnapshot{Worker: id, Contact: realworker.ContactPreview{Phone: p, Name: label}}, nil
			},
			SetActive: func(_ context.Context, sku string, active bool) (realworker.ProductActiveSnapshot, error) {
				writes++
				return realworker.ProductActiveSnapshot{Worker: id, SKU: sku, Active: active}, nil
			},
		}
	}
	if e = s.ConfigureRealMotorOperations(map[string]RealMotorOperations{idA: op(idA, "Alpha"), idB: op(idB, "Beta")}); e != nil {
		t.Fatal(e)
	}
	h := s.Handler()
	call := func(w, method, path, secret, host, body string, status int, contains string) {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/workspaces/"+w+"/motor"+path, strings.NewReader(body))
		if secret != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		r.Header.Set("Origin", host)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, r)
		if res.Code != status || !strings.Contains(res.Body.String(), contains) {
			t.Fatalf("%s got %d: %s", path, res.Code, res.Body.String())
		}
		if strings.Contains(res.Body.String(), idA) || strings.Contains(res.Body.String(), idB) {
			t.Fatal("worker identity leaked")
		}
	}
	call(a.ID, "GET", "/catalog?offset=0", token, origin, "", 200, "Alpha")
	call(b.ID, "GET", "/catalog?offset=0", token, origin, "", 200, "Beta")
	call(a.ID, "GET", "/catalog?offset=0", foreign, origin, "", 404, "")
	call(a.ID, "GET", "/catalog?offset=0", "", origin, "", 401, "")
	call(a.ID, "GET", "/catalog?offset=0&worker=beta", token, origin, "", 400, "")
	call(b.ID, "GET", "/conversations?offset=0&archived=false", token, origin, "", 200, "Beta")
	call(a.ID, "GET", "/conversations/555/messages?before=0", token, origin, "", 200, "Alpha")
	call(a.ID, "PUT", "/catalog/sku/active", foreign, origin, `{"activo":true}`, 404, "")
	call(a.ID, "PUT", "/catalog/sku/active", token, "https://foreign.example.test", `{"activo":true}`, 403, "")
	call(a.ID, "PUT", "/catalog/sku/active", token, origin, `{"activo":true,"activo":false}`, 400, "")
	call(a.ID, "PUT", "/catalog/sku/active", token, origin, `{"activo":true}`, 200, "true")
	if writes != 1 {
		t.Fatalf("unauthorized write: %d", writes)
	}
	if e = s.ConfigureRealMotorOperations(map[string]RealMotorOperations{idA: op(idB, "Beta")}); e != nil {
		t.Fatal(e)
	}
	call(a.ID, "GET", "/catalog?offset=0", token, origin, "", 503, "")
}
