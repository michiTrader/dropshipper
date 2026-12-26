//go:build linux

package motorpreview

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func requireUnixSocket(t *testing.T) {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(t.TempDir(), "probe.sock"))
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		if os.Getenv("DS_REQUIRE_UNIX_SOCKET") == "1" {
			t.Fatalf("required Unix socket unavailable: %v", err)
		}
		t.Skipf("Unix sockets unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
}

func TestSeparateProcess(t *testing.T) {
	requireUnixSocket(t)
	if os.Getenv("MOTOR_PREVIEW_HELPER") == "1" {
		w, err := Start("worker_a", func(context.Context) (store.TestMotorOverview, error) {
			return store.TestMotorOverview{Products: 7}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		fmt.Println(w.Socket())
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSeparateProcess$")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "MOTOR_PREVIEW_HELPER=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = cmd.Wait() }()
	scan := bufio.NewScanner(out)
	if !scan.Scan() {
		t.Fatalf("worker did not publish socket: %v", scan.Err())
	}
	socket := scan.Text()
	if !filepath.IsAbs(socket) || filepath.Base(socket) != "worker.sock" {
		t.Fatal("invalid worker socket output")
	}
	got, err := Read(context.Background(), socket, "worker_a")
	if err != nil || got.Products != 7 {
		t.Fatalf("read = %+v, %v", got, err)
	}
	if _, err = Read(context.Background(), socket, "worker_b"); err == nil {
		t.Fatal("accepted wrong identity")
	}
	if err = os.Chmod(filepath.Dir(socket), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = Read(context.Background(), socket, "worker_a"); err == nil {
		t.Fatal("accepted public socket directory")
	}
}

func TestFixedEndpoint(t *testing.T) {
	requireUnixSocket(t)
	w, err := Start("test", func(context.Context) (store.TestMotorOverview, error) { return store.TestMotorOverview{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", w.Socket())
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: time.Second}
	for _, path := range []string{"/", "/api/settings", endpoint + "?x=1"} {
		res, err := client.Get("http://local" + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
	}
	res, err := client.Post("http://local"+endpoint, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("POST: %d", res.StatusCode)
	}
	if err := os.Chmod(w.Socket(), 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(context.Background(), w.Socket(), "test"); err == nil {
		t.Fatal("accepted public socket")
	}
	if _, err := Start("../bad", func(context.Context) (store.TestMotorOverview, error) { return store.TestMotorOverview{}, nil }); err == nil {
		t.Fatal("accepted invalid identity")
	}
}

func TestRejectInvalidInputs(t *testing.T) {
	if _, err := Start("../bad", nil); err == nil {
		t.Fatal("accepted invalid start")
	}
	for _, socket := range []string{"worker.sock", "/tmp/other.sock", "/" + strings.Repeat("x", 108) + "/worker.sock"} {
		if _, err := Read(context.Background(), socket, "test"); err == nil {
			t.Fatalf("accepted %q", socket)
		}
	}
	if _, err := Read(context.Background(), "/tmp/worker.sock", "../bad"); err == nil {
		t.Fatal("accepted invalid identity")
	}
}

func TestOverviewDecoding(t *testing.T) {
	const good = `{"worker":"alpha","overview":{"productos":1,"contactos":2,"mensajes":3,"pedidos":4}}`
	if got, err := decodeOverview([]byte(good), "alpha"); err != nil || got.Contacts != 2 {
		t.Fatal("valid response rejected", err)
	}
	for _, body := range []string{
		strings.Replace(good, "alpha", "beta", 1),
		strings.Replace(good, `,"pedidos":4`, "", 1),
		strings.Replace(good, `"contactos":2`, `"contactos":-2`, 1),
		strings.Replace(good, `"contactos":2`, `"contactos":null`, 1),
		strings.Replace(good, `"contactos":2`, `"contactos":2,"extra":1`, 1),
		good + "{}",
	} {
		if _, err := decodeOverview([]byte(body), "alpha"); err == nil {
			t.Fatal("invalid response accepted", body)
		}
	}
}
