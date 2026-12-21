//go:build linux

package motorpreview

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSupervisorInvalidInputs(t *testing.T) {
	if _, err := NewSupervisor("relative"); err == nil {
		t.Fatal("accepted relative executable")
	}
	if _, err := NewPersistentSupervisor("/bin/false", "relative"); err == nil {
		t.Fatal("accepted relative state root")
	}
	s, err := NewSupervisor("/bin/false")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(context.Background(), "bad"); err == nil {
		t.Fatal("accepted invalid identity")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = s.Read(ctx, strings.Repeat("a", 43)); err != context.Canceled {
		t.Fatalf("canceled read: %v", err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(context.Background(), strings.Repeat("a", 43)); err == nil {
		t.Fatal("accepted read after close")
	}
}
func TestSupervisorFailedChildBackoff(t *testing.T) {
	s, err := NewSupervisor("/bin/false")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id := strings.Repeat("b", 43)
	if _, err = s.Read(context.Background(), id); err == nil {
		t.Fatal("accepted failed child")
	}
	if _, err = s.Read(context.Background(), id); err == nil || !strings.Contains(err.Error(), "backoff") {
		t.Fatalf("expected backoff, got %v", err)
	}
}
func TestSupervisorRejectsInvalidAnnouncement(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "worker")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf 'relative\\n'\nexec sleep 10\n"), 0700); err != nil {
		t.Fatal(err)
	}
	s, err := NewSupervisor(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Now()
	if _, err = s.Read(context.Background(), strings.Repeat("c", 43)); err == nil {
		t.Fatal("accepted relative socket")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("failed to stop child promptly")
	}
}

func TestSupervisorCrashRecovery(t *testing.T) {
	if os.Getenv("DS_REQUIRE_UNIX_SOCKET") != "1" {
		t.Skip("set DS_REQUIRE_UNIX_SOCKET=1 for real supervisor test")
	}
	requireUnixSocket(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	dir := t.TempDir()
	exe := filepath.Join(dir, "test-motor-worker")
	build := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", exe, "../../cmd/test-motor-worker")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build test worker: %v %s", err, out)
	}
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := NewSyntheticStateRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("r", 43)
	state, err := OpenSyntheticState(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = state.Store.EnsureContact(ctx, "fixture", "Synthetic", true); err != nil {
		t.Fatal(err)
	}
	if err = state.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := NewPersistentSupervisor(exe, root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	overview, err := s.Read(ctx, id)
	if err != nil || overview.Contacts != 1 {
		t.Fatalf("startup: %+v %v", overview, err)
	}
	w := s.workers[id]
	// Kill only this test-created child; never target a live service.
	if err = w.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if filepath.Base(w.socket) == "worker.sock" && strings.HasPrefix(filepath.Base(filepath.Dir(w.socket)), "motor-preview-") {
		_ = os.RemoveAll(filepath.Dir(w.socket)) // crash cannot run child cleanup
	}
	if _, err = s.Read(ctx, id); err == nil || !strings.Contains(err.Error(), "backoff") {
		t.Fatal("missing restart backoff", err)
	}
	time.Sleep(1100 * time.Millisecond)
	overview, err = s.Read(ctx, id)
	if err != nil || overview.Contacts != 1 {
		t.Fatalf("restart lost state: %+v %v", overview, err)
	}
	if s.workers[id] == w {
		t.Fatal("child did not restart")
	}
	socket := s.workers[id].socket
	if err = s.Stop(id); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(socket); !os.IsNotExist(err) {
		t.Fatal("socket not removed after graceful stop", err)
	}
}
