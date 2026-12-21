//go:build linux

package motorpreview

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var reservedWorkerID = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Supervisor manages synthetic test-motor-worker processes. The executable is
// trusted caller configuration, never an HTTP request parameter. The workers
// are not a security boundary between processes running under the same UID.
type Supervisor struct {
	mu         sync.Mutex
	executable string
	stateRoot  string
	workers    map[string]*supervisedWorker
	retryAfter map[string]time.Time
	closed     bool
}
type supervisedWorker struct {
	cmd    *exec.Cmd
	socket string
	done   chan struct{}
	stdin  io.WriteCloser
}

// NewSupervisor fixes the absolute worker executable for this supervisor's lifetime.
func NewSupervisor(executable string) (*Supervisor, error) {
	if !filepath.IsAbs(executable) || filepath.Clean(executable) != executable {
		return nil, errors.New("worker executable must be absolute")
	}
	info, err := os.Stat(executable)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("worker executable must be an executable regular file")
	}
	return &Supervisor{executable: executable, workers: make(map[string]*supervisedWorker), retryAfter: make(map[string]time.Time)}, nil
}

// NewPersistentSupervisor fixes an absolute synthetic state root at construction.
// The worker validates and creates its own identity-bound synthetic state.
func NewPersistentSupervisor(executable, stateRoot string) (*Supervisor, error) {
	if !filepath.IsAbs(stateRoot) || filepath.Clean(stateRoot) != stateRoot {
		return nil, errors.New("synthetic state root must be a clean absolute path")
	}
	supervisor, err := NewSupervisor(executable)
	if err != nil {
		return nil, err
	}
	supervisor.stateRoot = stateRoot
	return supervisor, nil
}

// Read starts the worker on demand and retrieves its typed overview. Failed
// workers are removed and may be started again after a one-second backoff.
func (s *Supervisor) Read(ctx context.Context, id string) (store.TestMotorOverview, error) {
	var value store.TestMotorOverview
	err := s.withWorker(ctx, id, func(socket string) error {
		var e error
		value, e = Read(ctx, socket, id)
		return e
	})
	return value, err
}

func (s *Supervisor) ReadPanel(ctx context.Context, id string) (store.TestMotorPanel, error) {
	var value store.TestMotorPanel
	err := s.withWorker(ctx, id, func(socket string) error {
		var e error
		value, e = ReadPanel(ctx, socket, id)
		return e
	})
	return value, err
}

func (s *Supervisor) withWorker(ctx context.Context, id string, read func(string) error) error {
	if !reservedWorkerID.MatchString(id) {
		return errors.New("invalid reserved worker identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("supervisor closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for key, when := range s.retryAfter {
		if time.Now().After(when) {
			delete(s.retryAfter, key)
		}
	}
	w := s.workers[id]
	if w != nil {
		select {
		case <-w.done:
			delete(s.workers, id)
			s.retryAfter[id] = time.Now().Add(time.Second)
			w = nil
		default:
		}
	}
	if w == nil {
		if len(s.workers) >= 8 || len(s.retryAfter) >= 32 {
			return errors.New("test supervisor capacity reached")
		}
		if time.Now().Before(s.retryAfter[id]) {
			return errors.New("worker restart backoff")
		}
		var err error
		w, err = s.start(ctx, id)
		if err != nil {
			s.retryAfter[id] = time.Now().Add(time.Second)
			return err
		}
		s.workers[id] = w
	}
	err := read(w.socket)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		stopWorker(w)
		delete(s.workers, id)
		s.retryAfter[id] = time.Now().Add(time.Second)
		return err
	}
	delete(s.retryAfter, id)
	return nil
}

func (s *Supervisor) start(ctx context.Context, id string) (*supervisedWorker, error) {
	args := []string{"--id", id, "--supervised"}
	if s.stateRoot != "" {
		args = append(args, "-state-root", s.stateRoot)
	}
	cmd := exec.Command(s.executable, args...)
	cmd.Env = []string{"TMPDIR=/tmp"}
	cmd.Stderr = nil // /dev/null; do not retain an inherited pipe
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	w := &supervisedWorker{cmd: cmd, done: make(chan struct{}), stdin: stdin}
	go func() { _ = cmd.Wait(); close(w.done) }()
	type result struct {
		path string
		err  error
	}
	results := make(chan result, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 128), 1024)
		if !scanner.Scan() {
			e := scanner.Err()
			if e == nil {
				e = io.ErrUnexpectedEOF
			}
			results <- result{err: e}
			return
		}
		results <- result{path: scanner.Text()}
	}()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	var first result
	select {
	case first = <-results:
	case <-w.done:
		stopWorker(w)
		return nil, errors.New("worker exited during startup")
	case <-ctx.Done():
		stopWorker(w)
		return nil, ctx.Err()
	case <-timer.C:
		stopWorker(w)
		return nil, errors.New("worker startup timeout")
	}
	if first.err != nil {
		stopWorker(w)
		return nil, fmt.Errorf("worker startup: %w", first.err)
	}
	// Enforce a single absolute socket path line before contacting it. The Read
	// function verifies ownership, permissions, endpoint, and the worker ID.
	if first.path == "" || strings.TrimSpace(first.path) != first.path || !filepath.IsAbs(first.path) {
		stopWorker(w)
		return nil, errors.New("invalid worker socket announcement")
	}
	w.socket = first.path
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err = Read(probeCtx, w.socket, id); err != nil {
		stopWorker(w)
		return nil, fmt.Errorf("worker validation: %w", err)
	}
	select {
	case <-w.done:
		return nil, errors.New("worker exited during validation")
	default:
	}
	return w, nil
}
func stopWorker(w *supervisedWorker) {
	_ = w.stdin.Close()
	select {
	case <-w.done:
		return
	default:
	}
	_ = w.cmd.Process.Signal(syscall.SIGTERM)
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-w.done:
	case <-timer.C:
		_ = w.cmd.Process.Kill()
		<-w.done
	}
}

// Stop releases one synthetic worker, allowing an explicit restart on next read.
func (s *Supervisor) Stop(id string) error {
	if !reservedWorkerID.MatchString(id) {
		return errors.New("invalid reserved worker identity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("supervisor closed")
	}
	if w := s.workers[id]; w != nil {
		stopWorker(w)
		delete(s.workers, id)
	}
	delete(s.retryAfter, id)
	return nil
}

// Close stops and reaps every worker. It is safe to call more than once.
func (s *Supervisor) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var wg sync.WaitGroup
	for _, w := range s.workers {
		wg.Add(1)
		go func(w *supervisedWorker) { defer wg.Done(); stopWorker(w) }(w)
	}
	wg.Wait()
	clear(s.workers)
	return nil
}
