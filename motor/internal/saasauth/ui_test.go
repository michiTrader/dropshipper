package saasauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestWorkspaceUIAssets(t *testing.T) {
	r, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := New("https://saas.example.test", r, &mockProvider{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/saas/", "/saas/app.js", "/saas/operations.js", "/saas/whatsapp.js", "/saas/inbox.js", "/saas/assistant.js", "/saas/money.js", "/saas/styles.css", "/saas/sw.js", "/saas/manifest.webmanifest", "/saas/icon-192.png", "/saas/icon-512.png", "/saas/fonts/barlow-latin-400-normal.woff2"} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "https://saas.example.test"+p, nil))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("asset %s: %d headers %v", p, w.Code, w.Header())
		}
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "https://saas.example.test/saas/unknown", nil))
	if w.Code != 404 {
		t.Fatal("unexpected static file")
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://saas.example.test/saas/", nil))
	if w.Code != 403 {
		t.Fatal("insecure request accepted")
	}
}

// Optional end-to-end test uses a temporary registry and a loopback HTTPS
// test server. Real Google is deliberately not contacted.
func TestWorkspaceBrowser(t *testing.T) {
	if os.Getenv("DS_BROWSER_TEST") != "1" && os.Getenv("DS_DOM_TEST") != "1" {
		t.Skip("set DS_BROWSER_TEST=1 with Playwright/Chromium or DS_DOM_TEST=1 with jsdom")
	}
	ctx := context.Background()
	r, err := tenancy.Open(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	u, err := r.ResolveGoogleIdentity(ctx, "demo", "demo@example.test", "Cuenta de prueba")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := r.IssueSession(ctx, u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var handler http.Handler
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	server.StartTLS()
	defer server.Close()
	var s *Server
	pilotKey := ""
	if os.Getenv("DS_PILOT_UI") == "1" {
		pilotKey = strings.Repeat("abcd1234", 8)
		hash := sha256.Sum256([]byte(pilotKey))
		s, err = NewPilot(ctx, server.URL, r, hex.EncodeToString(hash[:]))
		secret = ""
	} else {
		s, err = New(server.URL, r, &mockProvider{})
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureWhatsAppCloud(bytes.Repeat([]byte{3}, 32), &mockCloudVerifier{}); err != nil {
		t.Fatal(err)
	}
	handler = s.Handler()
	script := "testdata/workspace-browser.cjs"
	if os.Getenv("DS_DOM_TEST") == "1" {
		script = "testdata/workspace-dom.cjs"
	}
	cmd := exec.Command("node", script)
	cmd.Env = append(os.Environ(), "DS_TEST_ORIGIN="+server.URL, "DS_TEST_SESSION="+secret, "DS_TEST_PILOT_KEY="+pilotKey)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, output)
	}
	t.Log(string(output))
}
