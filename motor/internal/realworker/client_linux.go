//go:build linux

package realworker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"
)

// ReadOverview is the prospective broker's fixed IPC operation. Callers must
// authorize the SaaS workspace before resolving its worker ID and key from
// trusted configuration; never take either directly from a browser request.
func ReadOverview(ctx context.Context, id, key string) (Snapshot, error) {
	if !ValidID(id) || ValidateKey(key) != nil {
		return Snapshot{}, errors.New("invalid worker IPC configuration")
	}
	path := SocketPath(id)
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0660 ||
		info.Sys().(*syscall.Stat_t).Uid != 0 {
		return Snapshot{}, errors.New("worker socket unavailable")
	}
	dial := net.Dialer{Timeout: 3 * time.Second}
	return readOverview(ctx, id, key, func(ctx context.Context) (net.Conn, error) {
		c, err := dial.DialContext(ctx, "unix", path)
		if err != nil {
			return nil, err
		}
		return c, nil
	})
}

func readOverview(ctx context.Context, id, key string, dial func(context.Context) (net.Conn, error)) (Snapshot, error) {
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("worker redirect rejected") },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+Host+Endpoint, nil)
	if err != nil {
		return Snapshot{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return Snapshot{}, errors.New("worker unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Snapshot{}, errors.New("worker overview unavailable")
	}
	lim := &io.LimitedReader{R: resp.Body, N: 8193}
	dec := json.NewDecoder(lim)
	dec.DisallowUnknownFields()
	var snapshot Snapshot
	if err = dec.Decode(&snapshot); err != nil || snapshot.Worker != id {
		return Snapshot{}, errors.New("worker response rejected")
	}
	if err = dec.Decode(new(any)); err != io.EOF || lim.N <= 0 {
		return Snapshot{}, errors.New("worker response rejected")
	}
	return snapshot, nil
}
