package realworker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestFixedAuthenticatedIPC(t *testing.T) {
	key := strings.Repeat("ab", 32)
	reads := 0
	h, err := NewHandler("worker-A", key, func(context.Context) (store.Stats, error) {
		reads++
		return store.Stats{PendingApproval: 12}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, method, path, token string
		status                    int
	}{
		{Host, "GET", Endpoint, "", 401},
		{Host, "GET", Endpoint, strings.Repeat("de", 32), 401},
		{Host, "GET", "/api/ajustes", key, 404},
		{Host, "GET", Endpoint + "?worker=other", key, 404},
		{"other", "GET", Endpoint, key, 404},
		{Host, "POST", Endpoint, key, 404},
		{Host, "GET", Endpoint, key, 200},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Host = tc.host
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v: got %d", tc, w.Code)
		}
		if w.Code == 200 {
			var snapshot Snapshot
			if err := json.Unmarshal(w.Body.Bytes(), &snapshot); err != nil || snapshot.Worker != "worker-A" || snapshot.Stats.PendingApproval != 12 {
				t.Fatalf("wrong response: %+v %v", snapshot, err)
			}
		}
	}
	r := httptest.NewRequest("GET", Endpoint, nil)
	r.Host = Host
	r.Header.Add("Authorization", "Bearer "+key)
	r.Header.Add("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || reads != 1 {
		t.Fatal("unexpected reader call")
	}
}

func TestWorkerInvalidIdentityAndKey(t *testing.T) {
	for _, id := range []string{"", "../Vantora", "a/b", "a b", strings.Repeat("a", 65)} {
		if ValidID(id) {
			t.Fatal("accepted invalid worker id", id)
		}
	}
	for _, key := range []string{"", "bad", strings.Repeat("A", 63), strings.Repeat("z", 64)} {
		if ValidateKey(key) == nil {
			t.Fatal("accepted invalid key")
		}
	}
}
