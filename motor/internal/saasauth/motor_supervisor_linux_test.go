//go:build linux

package saasauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestManagedMotorRecovery(t *testing.T) {
	if os.Getenv("DS_REQUIRE_UNIX_SOCKET") != "1" {
		t.Skip("set DS_REQUIRE_UNIX_SOCKET=1 for real subprocess recovery test")
	}
	rootDir, err := os.MkdirTemp("", "ds-managed-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rootDir) })
	probe, err := net.Listen("unix", filepath.Join(rootDir, "probe.sock"))
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Fatal("required Unix sockets unavailable", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	probe.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	bin := filepath.Join(rootDir, "test-motor-worker")
	build := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", bin, "../../cmd/test-motor-worker")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build synthetic worker: %v %s", e, output)
	}
	if err := os.Chmod(bin, 0700); err != nil {
		t.Fatal(err)
	}
	stateRoot, err := motorpreview.NewSyntheticStateRoot(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	regPath := filepath.Join(rootDir, "registry.db")
	reg, err := tenancy.Open(regPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { reg.Close() }()
	u, err := reg.ResolveGoogleIdentity(ctx, "managed-owner", "owner@example.test", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.ResolveGoogleIdentity(ctx, "managed-other", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}
	create := func(name string) (tenancy.Workspace, string) {
		t.Helper()
		w, e := reg.CreateWorkspace(ctx, u.ID, name, "products", "COP")
		if e != nil {
			t.Fatal(e)
		}
		id, e := reg.ReserveTestMotor(ctx, w.ID)
		if e != nil {
			t.Fatal(e)
		}
		return w, id
	}
	a, idA := create("Synthetic A")
	b, idB := create("Synthetic B")
	seed := func(id string, first, last int) {
		t.Helper()
		state, e := motorpreview.OpenSyntheticState(stateRoot, id)
		if e != nil {
			t.Fatal(e)
		}
		defer state.Close()
		for i := first; i <= last; i++ {
			phone := fmt.Sprintf("fixture-%d", i)
			if _, e = state.Store.EnsureContact(ctx, phone, "Synthetic", true); e != nil {
				t.Fatal(e)
			}
			if _, e = state.Store.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "Synthetic"}); e != nil {
				t.Fatal(e)
			}
		}
	}
	seed(idA, 1, 1)
	seed(idB, 1, 3)
	token, err := reg.IssueSession(ctx, u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := reg.IssueSession(ctx, other.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://saas.example.test"
	start := func() (*motorpreview.Supervisor, http.Handler) {
		t.Helper()
		sup, e := motorpreview.NewPersistentSupervisor(bin, stateRoot)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { sup.Close() })
		s, e := New(origin, reg, &mockProvider{})
		if e != nil {
			t.Fatal(e)
		}
		if e = s.ConfigureTestMotorSupervisor(sup, []string{idA, idB}); e != nil {
			t.Fatal(e)
		}
		return sup, s.Handler()
	}
	request := func(h http.Handler, w tenancy.Workspace, secret string, code int, count int64) {
		t.Helper()
		r := httptest.NewRequest("GET", origin+"/api/workspaces/"+w.ID+"/motor/overview", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != code {
			t.Fatalf("status %d want %d: %s", out.Code, code, out.Body)
		}
		if code == 200 {
			panelRequest := httptest.NewRequest("GET", origin+"/saas/motor/"+w.ID+"/data", nil)
			panelRequest.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
			panelResponse := httptest.NewRecorder()
			h.ServeHTTP(panelResponse, panelRequest)
			var snap struct {
				Panel store.TestMotorPanel `json:"panel"`
			}
			if panelResponse.Code != 200 || json.Unmarshal(panelResponse.Body.Bytes(), &snap) != nil || int64(len(snap.Panel.Contacts)) != count || int64(len(snap.Panel.Messages)) != count {
				t.Fatalf("wrong panel snapshot: %s", panelResponse.Body)
			}
			var v struct {
				Summary store.TestMotorOverview `json:"resumen"`
			}
			if e := json.Unmarshal(out.Body.Bytes(), &v); e != nil || v.Summary.Contacts != count || v.Summary.Messages != count {
				t.Fatalf("incorrect worker state: %s", out.Body)
			}
		}
	}
	sup, h := start()
	request(h, a, otherToken, 404, 0)
	request(h, a, token, 200, 1)
	request(h, b, token, 200, 3)
	if err = sup.Stop(idA); err != nil {
		t.Fatal(err)
	}
	seed(idA, 2, 2) // trusted synthetic fixture changes only while worker stopped
	request(h, a, token, 200, 2)
	request(h, b, token, 200, 3)
	if err = sup.Close(); err != nil {
		t.Fatal(err)
	}
	// The worker files and reservation IDs survive a full supervisor+registry restart.
	if err = reg.Close(); err != nil {
		t.Fatal(err)
	}
	reg, err = tenancy.Open(regPath)
	if err != nil {
		t.Fatal(err)
	}
	if id, e := reg.ReserveTestMotor(ctx, a.ID); e != nil || id != idA {
		t.Fatal("binding lost", e)
	}
	sup, h = start()
	request(h, b, token, 200, 3)
	request(h, a, token, 200, 2)
	request(h, b, otherToken, 404, 0)
	if err = sup.Close(); err != nil {
		t.Fatal(err)
	}
}
