// Package realworker is a bounded IPC contract for isolated Motor runtimes.
// It is intentionally not a general HTTP proxy, a tenant authorization layer,
// or a replacement for the Motor panel.
package realworker

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const Endpoint = "/v1/overview"
const Host = "worker.internal"

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func ValidID(id string) bool { return validID.MatchString(id) }

// ValidateKey accepts only a dedicated per-worker 256-bit secret, not a user
// login key, a Motor admin token or a shared credential across businesses.
func ValidateKey(key string) error {
	b, err := hex.DecodeString(key)
	if err != nil || len(b) != 32 {
		return errors.New("invalid worker IPC key")
	}
	return nil
}

type Snapshot struct {
	Worker string      `json:"worker"`
	Stats  store.Stats `json:"stats"`
}

func NewHandler(id, key string, read func(context.Context) (store.Stats, error)) (http.Handler, error) {
	return newHandler(id, key, read, nil)
}

// NewStoreHandler exposes the bounded operational view of this worker database.
func NewStoreHandler(id, key string, st *store.Store) (http.Handler, error) {
	if st == nil {
		return nil, errors.New("invalid worker store")
	}
	return newHandler(id, key, st.Stats, st)
}

func newHandler(id, key string, read func(context.Context) (store.Stats, error), st *store.Store) (http.Handler, error) {
	if !ValidID(id) || ValidateKey(key) != nil || read == nil {
		return nil, errors.New("invalid worker IPC configuration")
	}
	expected := sha256.Sum256([]byte("Bearer " + key))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		values := r.Header.Values("Authorization")
		received := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if len(values) != 1 || subtle.ConstantTimeCompare(expected[:], received[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Host != Host {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if r.URL.Path != Endpoint && st != nil {
			serveOperations(ctx, w, r, id, st)
			return
		}
		if r.RequestURI != Endpoint || r.Method != http.MethodGet || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		stats, err := read(ctx)
		if err != nil {
			http.Error(w, "overview unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(Snapshot{Worker: id, Stats: stats})
	}), nil
}
