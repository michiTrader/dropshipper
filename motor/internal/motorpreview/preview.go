//go:build linux

// Package motorpreview provides a local-only synthetic overview transport.
// It is a test utility, not an authentication or tenant isolation boundary.
package motorpreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const endpoint = "/test-motor/overview"
const panelEndpoint = "/test-motor/panel"

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type response struct {
	Worker   string                  `json:"worker"`
	Overview store.TestMotorOverview `json:"overview"`
}

// Worker owns a freshly created private socket directory. Reader must return
// synthetic data only. Processes sharing the same OS account are trusted.
type Worker struct {
	dir, socket string
	server      *http.Server
	listener    net.Listener
}

func Start(id string, reader func(context.Context) (store.TestMotorOverview, error)) (*Worker, error) {
	return StartWithPanel(id, reader, nil)
}

func StartWithPanel(id string, reader func(context.Context) (store.TestMotorOverview, error), panel func(context.Context) (store.TestMotorPanel, error)) (*Worker, error) {
	if !validID.MatchString(id) || reader == nil {
		return nil, errors.New("invalid worker identity or reader")
	}
	dir, err := os.MkdirTemp("", "motor-preview-")
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*Worker, error) { os.RemoveAll(dir); return nil, e }
	socket := filepath.Join(dir, "worker.sock")
	if !filepath.IsAbs(socket) || len(socket) > 107 {
		return fail(errors.New("invalid or too-long Unix socket path"))
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return fail(err)
	}
	if err = os.Chmod(socket, 0600); err != nil {
		listener.Close()
		return fail(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != "local" || (r.URL.Path != endpoint && (r.URL.Path != panelEndpoint || panel == nil)) || r.URL.RawQuery != "" || r.ContentLength != 0 {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == panelEndpoint {
			value, e := panel(r.Context())
			if e != nil || !validPanel(value) {
				http.Error(w, "panel unavailable", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(panelResponse{Worker: id, Panel: value})
			return
		}
		value, e := reader(r.Context())
		if e != nil || !validOverview(value) {
			http.Error(w, "overview unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(response{Worker: id, Overview: value})
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 3 * time.Second, MaxHeaderBytes: 4096}
	worker := &Worker{dir: dir, socket: socket, server: srv, listener: listener}
	go func() { _ = srv.Serve(listener) }()
	return worker, nil
}
func (w *Worker) Socket() string { return w.socket }
func (w *Worker) Close() error {
	err := w.server.Close()
	listenerErr := w.listener.Close()
	if errors.Is(listenerErr, net.ErrClosed) {
		listenerErr = nil
	}
	removeErr := os.RemoveAll(w.dir)
	return errors.Join(err, listenerErr, removeErr)
}

// Read contacts exactly the fixed overview endpoint over a private Unix socket.
// The identity is a routing check, not cryptographic process authentication.
func Read(ctx context.Context, socket, expectedID string) (store.TestMotorOverview, error) {
	raw, err := readRaw(ctx, socket, expectedID, endpoint, 4096)
	if err != nil {
		return store.TestMotorOverview{}, err
	}
	return decodeOverview(raw, expectedID)
}

func readRaw(ctx context.Context, socket, expectedID, route string, max int64) ([]byte, error) {
	if !validID.MatchString(expectedID) || !filepath.IsAbs(socket) || len(socket) > 107 || filepath.Base(socket) != "worker.sock" {
		return nil, errors.New("invalid socket or worker identity")
	}
	if err := checkPrivate(filepath.Dir(socket), true); err != nil {
		return nil, err
	}
	if err := checkPrivate(socket, false); err != nil {
		return nil, err
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local"+route, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("overview status %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil || int64(len(raw)) > max {
		return nil, errors.New("invalid overview response size")
	}
	return raw, nil
}

func validOverview(v store.TestMotorOverview) bool {
	return v.Products >= 0 && v.Contacts >= 0 && v.Messages >= 0 && v.Orders >= 0
}

// Require a complete typed response; malformed or missing counters must not
// be mistaken for an empty business.
func decodeOverview(raw []byte, expectedID string) (store.TestMotorOverview, error) {
	var zero store.TestMotorOverview
	var value struct {
		Worker   string `json:"worker"`
		Overview *struct {
			Products *int64 `json:"productos"`
			Contacts *int64 `json:"contactos"`
			Messages *int64 `json:"mensajes"`
			Orders   *int64 `json:"pedidos"`
		} `json:"overview"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&value); err != nil || d.Decode(new(any)) != io.EOF || value.Worker != expectedID || value.Overview == nil {
		return zero, errors.New("invalid overview or worker identity")
	}
	v := value.Overview
	if v.Products == nil || v.Contacts == nil || v.Messages == nil || v.Orders == nil {
		return zero, errors.New("missing overview counter")
	}
	result := store.TestMotorOverview{Products: *v.Products, Contacts: *v.Contacts, Messages: *v.Messages, Orders: *v.Orders}
	if !validOverview(result) {
		return zero, errors.New("invalid overview counter")
	}
	return result, nil
}
func checkPrivate(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || (dir && (!info.IsDir() || info.Mode().Perm() != 0700)) || (!dir && (info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600)) {
		return errors.New("unsafe socket permissions or owner")
	}
	return nil
}
