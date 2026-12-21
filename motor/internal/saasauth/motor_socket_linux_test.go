//go:build linux

package saasauth

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/motorpreview"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

// Helper runs only as a subprocess of the test. It never opens existing data.
func TestMotorSocketHelper(t *testing.T) {
	id := os.Getenv("DS_TEST_SOCKET_WORKER_ID")
	if id == "" {
		return
	}
	count, err := strconv.Atoi(os.Getenv("DS_TEST_SOCKET_COUNT"))
	if err != nil || count < 1 || count > 4 {
		t.Fatal("invalid fixture")
	}
	st, err := store.OpenPath(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i := 0; i < count; i++ {
		phone := fmt.Sprintf("demo-%d", i)
		if _, err = st.EnsureContact(t.Context(), phone, "Synthetic", true); err != nil {
			t.Fatal(err)
		}
		if _, err = st.AddMessage(t.Context(), store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "Synthetic"}); err != nil {
			t.Fatal(err)
		}
	}
	w, err := motorpreview.Start(id, st.ReadTestMotorOverview)
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EAFNOSUPPORT) {
		fmt.Println("SOCKET_UNAVAILABLE")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	fmt.Println(w.Socket())
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func startMotorSocketProcess(t *testing.T, id string, count int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMotorSocketHelper$")
	cmd.Env = append(os.Environ(), "DS_TEST_SOCKET_WORKER_ID="+id, "DS_TEST_SOCKET_COUNT="+strconv.Itoa(count))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = cmd.Wait() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("worker startup: %v", err)
	}
	path := strings.TrimSpace(line)
	if path == "SOCKET_UNAVAILABLE" {
		if os.Getenv("DS_REQUIRE_UNIX_SOCKET") == "1" {
			t.Fatal("required Unix socket is unavailable")
		}
		t.Skip("Unix socket unavailable in this environment")
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("worker startup failed: %s", path)
	}
	return path
}

func TestMotorSocketRoutingAcrossProcesses(t *testing.T) {
	ctx := t.Context()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	u, err := reg.ResolveGoogleIdentity(ctx, "socket-test", "socket@example.test", "Socket")
	if err != nil {
		t.Fatal(err)
	}
	other, err := reg.ResolveGoogleIdentity(ctx, "socket-other", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}
	reserve := func(name string) (tenancy.Workspace, string) {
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
	a, idA := reserve("Synthetic A")
	b, idB := reserve("Synthetic B")
	token, err := reg.IssueSession(ctx, u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := reg.IssueSession(ctx, other.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	socketA := startMotorSocketProcess(t, idA, 1)
	socketB := startMotorSocketProcess(t, idB, 3)
	const origin = "https://saas.example.test"
	s, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureTestMotorSockets(map[string]string{idA: socketA, idB: socketA}); err == nil {
		t.Fatal("duplicate socket accepted")
	}
	if err = s.ConfigureTestMotorSockets(map[string]string{idA: socketA, idB: socketB}); err != nil {
		t.Fatal(err)
	}
	request := func(h http.Handler, w tenancy.Workspace, secret string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", origin+"/api/workspaces/"+w.ID+"/motor/overview", nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != code {
			t.Fatalf("response %d want %d: %s", out.Code, code, out.Body)
		}
		return out
	}
	h := s.Handler()
	request(h, a, otherToken, 404)
	for _, fixture := range []struct {
		w     tenancy.Workspace
		count int64
	}{{a, 1}, {b, 3}, {a, 1}} {
		out := request(h, fixture.w, token, 200)
		var body struct {
			Overview store.TestMotorOverview `json:"resumen"`
		}
		if err = json.Unmarshal(out.Body.Bytes(), &body); err != nil || body.Overview.Contacts != fixture.count || body.Overview.Messages != fixture.count {
			t.Fatalf("wrong process: %s", out.Body)
		}
	}
	// A swapped trusted configuration still fails the worker identity check.
	wrong, _ := New(origin, reg, &mockProvider{})
	if err = wrong.ConfigureTestMotorSockets(map[string]string{idA: socketB, idB: socketA}); err != nil {
		t.Fatal(err)
	}
	request(wrong.Handler(), a, token, 503)
}
