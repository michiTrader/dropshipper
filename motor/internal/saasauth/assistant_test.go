package saasauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestAssistantSettingsAPI(t *testing.T) {
	ctx := context.Background()
	r, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	identity := func(n string) (tenancy.User, string) {
		t.Helper()
		u, e := r.ResolveGoogleIdentity(ctx, n, n+"@example.test", n)
		if e != nil {
			t.Fatal(e)
		}
		secret, e := r.IssueSession(ctx, u.ID, time.Hour)
		if e != nil {
			t.Fatal(e)
		}
		return u, secret
	}
	a, sa := identity("a")
	_, sb := identity("b")
	w1, e := r.CreateWorkspace(ctx, a.ID, "Uno", "mixed", "COP")
	if e != nil {
		t.Fatal(e)
	}
	w2, e := r.CreateWorkspace(ctx, a.ID, "Dos", "mixed", "COP")
	if e != nil {
		t.Fatal(e)
	}
	const origin = "https://saas.example.test"
	s, e := New(origin, r, &mockProvider{})
	if e != nil {
		t.Fatal(e)
	}
	h := s.Handler()
	req := func(method, id, body, secret, from string, want int) string {
		t.Helper()
		request := httptest.NewRequest(method, origin+"/api/workspaces/"+id+"/assistant", strings.NewReader(body))
		if secret != "" {
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: secret})
		}
		if from != "" {
			request.Header.Set("Origin", from)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		if response.Code != want || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s wanted %d got %d %s", method, want, response.Code, response.Body)
		}
		return response.Body.String()
	}
	const input = `{"nombre":"Asistente Uno","tono":"Conciso","instrucciones":"No enviar","modo":"manual"}`
	req("GET", w1.ID, "", "", "", 401)
	req("GET", w1.ID, "", sb, "", 404)
	req("PUT", w1.ID, input, sb, origin, 404)
	req("PUT", w1.ID, input, sa, "https://otra.example", 403)
	req("PUT", w1.ID, strings.Replace(input, "\"manual\"", "\"automatic\"", 1), sa, origin, 400)
	req("PUT", w1.ID, strings.Replace(input, "{", `{"api_key":"fake",`, 1), sa, origin, 400)
	if got := req("GET", w1.ID, "", sa, "", 200); !strings.Contains(got, `"modo":"manual"`) || strings.Contains(got, "Asistente Uno") {
		t.Fatal("invalid default")
	}
	if got := req("PUT", w1.ID, input, sa, origin, 200); !strings.Contains(got, "Asistente Uno") {
		t.Fatal("save response")
	}
	if got := req("GET", w2.ID, "", sa, "", 200); strings.Contains(got, "Asistente Uno") {
		t.Fatal("assistant crossed workspace")
	}
	if got := req("GET", w1.ID, "", sa, "", 200); !strings.Contains(got, "Asistente Uno") {
		t.Fatal("assistant not present")
	}
	req("PUT", w1.ID, strings.Replace(input, "\"manual\"", "\"off\"", 1), sa, origin, 200)
	if got := req("GET", w1.ID, "", sa, "", 200); !strings.Contains(got, `"modo":"off"`) {
		t.Fatal("off not saved")
	}
}
