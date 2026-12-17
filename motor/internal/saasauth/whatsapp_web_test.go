package saasauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/saasweb"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

type testQRProvider struct{}
type testQRSession struct{ events chan saasweb.Event }

func (testQRProvider) Start(context.Context) (saasweb.Session, error) {
	ch := make(chan saasweb.Event, 1)
	ch <- saasweb.Event{Kind: saasweb.EventQR, Code: "synthetic-qr-test", TTL: time.Minute}
	return &testQRSession{events: ch}, nil
}
func (s *testQRSession) Events() <-chan saasweb.Event { return s.events }
func (s *testQRSession) Close() error                 { return nil }

func TestWebPairingAPI(t *testing.T) {
	ctx := context.Background()
	reg, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	const origin = "https://saas.example.test"
	s, err := New(origin, reg, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	setup := func(name string) (tenancy.Workspace, string, tenancy.WhatsAppConnection) {
		t.Helper()
		u, e := reg.ResolveGoogleIdentity(ctx, name, name+"@example.test", name)
		if e != nil {
			t.Fatal(e)
		}
		ws, e := reg.CreateWorkspace(ctx, u.ID, name, "mixed", "COP")
		if e != nil {
			t.Fatal(e)
		}
		session, e := reg.IssueSession(ctx, u.ID, time.Hour)
		if e != nil {
			t.Fatal(e)
		}
		c, e := reg.SaveWhatsAppConnection(ctx, u.ID, ws.ID, "", tenancy.WhatsAppConnectionInput{Name: name, Phone: "+12025550101", Channel: "web"})
		if e != nil {
			t.Fatal(e)
		}
		return ws, session, c
	}
	a, sa, ca := setup("A")
	b, sb, _ := setup("B")
	h := s.Handler()
	req := func(method, path, session, from string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, nil)
		if session != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		if from != "" {
			r.Header.Set("Origin", from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s => %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable response")
		}
		return w.Body.String()
	}
	path := "/api/workspaces/" + a.ID + "/whatsapp-connections/" + ca.ID
	req("POST", path+"/web", sa, origin, 503)
	pairing, err := saasweb.New(reg, testQRProvider{})
	if err != nil {
		t.Fatal(err)
	}
	defer pairing.Close()
	if err = s.ConfigureWebLink(pairing); err != nil {
		t.Fatal(err)
	}
	req("POST", path+"/web", sa, "", 403)
	req("POST", path+"/web", sb, origin, 404)
	req("GET", path+"/web", "", "", 401)
	req("GET", "/api/workspaces/"+b.ID+"/whatsapp-connections/"+ca.ID+"/web", sb, "", 404)
	req("POST", path+"/web", sa, origin, 200)
	deadline := time.Now().Add(time.Second)
	for {
		out := req("GET", path+"/web", sa, "", 200)
		if strings.Contains(out, "data:image/png;base64,") {
			if strings.Contains(out, "synthetic-qr-test") {
				t.Fatal("raw QR leaked")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("QR unavailable")
		}
		time.Sleep(10 * time.Millisecond)
	}
	req("GET", path+"/web", sb, "", 404)
	req("DELETE", path+"/web", sa, origin, 204)
	if strings.Contains(req("GET", path+"/web", sa, "", 200), "data:image/png") {
		t.Fatal("cancelled QR still visible")
	}
	req("DELETE", path, sa, origin, 204)
	req("GET", path+"/web", sa, "", 400)
}
