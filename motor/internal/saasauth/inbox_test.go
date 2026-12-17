package saasauth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func TestSignedInboxIsolation(t *testing.T) {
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
	key := bytes.Repeat([]byte{4}, 32)
	if err = s.ConfigureWhatsAppCloud(key, &mockCloudVerifier{}); err != nil {
		t.Fatal(err)
	}
	const secret = "synthetic-app-secret-123456789"
	const token = "synthetic-verification-token-123456789"
	h := s.Handler()
	req := func(method, path, body, session, sig, from string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if session != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		if sig != "" {
			r.Header.Set("X-Hub-Signature-256", sig)
		}
		if from != "" {
			r.Header.Set("Origin", from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, strings.Split(path, "?")[0], w.Code, want, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable response")
		}
		return w
	}
	req("POST", "/webhooks/whatsapp", "", "", "", "", 503)
	if err = s.ConfigureWebhook(secret, token); err != nil {
		t.Fatal(err)
	}
	req("GET", "/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=123", "", "", "", "", 403)
	result := req("GET", "/webhooks/whatsapp?hub.mode=subscribe&hub.verify_token="+token+"&hub.challenge=123", "", "", "", "", 200)
	if result.Body.String() != "123" {
		t.Fatal("bad challenge")
	}
	setup := func(name, phone, provider string) (tenancy.Workspace, string, string) {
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
		c, e := reg.SaveWhatsAppConnection(ctx, u.ID, ws.ID, "", tenancy.WhatsAppConnectionInput{Name: name, Phone: phone, Channel: "cloud_api"})
		if e != nil {
			t.Fatal(e)
		}
		_, e = reg.SaveVerifiedWhatsAppCloud(ctx, u.ID, ws.ID, c.ID, provider, phone, "fictional-secret", key)
		if e != nil {
			t.Fatal(e)
		}
		return ws, session, c.ID
	}
	a, sa, ca := setup("A", "+12025550101", "12345")
	b, sb, _ := setup("B", "+12025550102", "67890")
	body := func(provider, id, text string) string {
		return fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":"1000","changes":[{"field":"messages","value":{"messaging_product":"whatsapp","metadata":{"phone_number_id":%q},"messages":[{"from":"12025550190","id":%q,"timestamp":"%d","type":"text","text":{"body":%q}}]}}]}]}`, provider, id, time.Now().Unix()+1, text)
	}
	sign := func(body string) string {
		m := hmac.New(sha256.New, []byte(secret))
		m.Write([]byte(body))
		return "sha256=" + hex.EncodeToString(m.Sum(nil))
	}
	x := body("12345", "wamid.synthetic1", "Mensaje demo A")
	req("POST", "/webhooks/whatsapp", x, "", "", "", 403)
	req("POST", "/webhooks/whatsapp", x+" ", "", sign(x), "", 403)
	req("POST", "/webhooks/whatsapp", x, "", sign(x), "", 200)
	req("POST", "/webhooks/whatsapp", x, "", sign(x), "", 200)
	y := body("67890", "wamid.synthetic2", "Mensaje demo B")
	req("POST", "/webhooks/whatsapp", y, "", sign(y), "", 200)
	unknown := body("77777", "wamid.unknown", "No route")
	req("POST", "/webhooks/whatsapp", unknown, "", sign(unknown), "", 200)
	base := func(ws tenancy.Workspace) string { return "/api/workspaces/" + ws.ID + "/conversations" }
	req("GET", base(a), "", "", "", "", 401)
	req("GET", base(a), "", sb, "", "", 404)
	var rows []tenancy.Conversation
	w := req("GET", base(a), "", sa, "", "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0].LastMessage != "Mensaje demo A" {
		t.Fatalf("bad conversations: %s", w.Body)
	}
	messages := base(a) + "/" + rows[0].ID + "/messages"
	w = req("GET", messages, "", sa, "", "", 200)
	var msgs []tenancy.ConversationMessage
	if err := json.Unmarshal(w.Body.Bytes(), &msgs); err != nil || len(msgs) != 1 || msgs[0].Text != "Mensaje demo A" {
		t.Fatalf("bad messages: %s", w.Body)
	}
	req("GET", base(b)+"/"+rows[0].ID+"/messages", "", sb, "", "", 404)
	if strings.Contains(req("GET", base(b), "", sb, "", "", 200).Body.String(), "Mensaje demo A") {
		t.Fatal("cross-workspace leak")
	}
	draft := base(a) + "/" + rows[0].ID + "/draft"
	if w := req("GET", draft, "", sa, "", "", 200); !strings.Contains(w.Body.String(), `"texto":""`) {
		t.Fatal("nonempty draft")
	}
	req("PUT", draft, `{"texto":"Respuesta demo"}`, sa, "", origin, 200)
	if w := req("GET", draft, "", sa, "", "", 200); !strings.Contains(w.Body.String(), "Respuesta demo") {
		t.Fatal("draft not persisted")
	}
	req("GET", draft, "", sb, "", "", 404)
	req("PUT", draft, `{"texto":"intrusion"}`, sb, "", origin, 404)
	req("GET", base(b)+"/"+rows[0].ID+"/draft", "", sb, "", "", 404)
	req("PUT", draft, `{"texto":"bad"}`, sa, "", "", 403)
	req("PUT", draft, `{"texto":"bad","send":true}`, sa, "", origin, 400)
	req("PUT", draft, `{"texto":null}`, sa, "", origin, 400)
	req("DELETE", draft, "", sa, "", origin, 200)
	if w := req("GET", draft, "", sa, "", "", 200); !strings.Contains(w.Body.String(), `"texto":""`) {
		t.Fatal("draft not cleared")
	}
	req("DELETE", "/api/workspaces/"+a.ID+"/whatsapp-connections/"+ca, "", sa, "", origin, 204)
	z := body("12345", "wamid.after", "After disable")
	req("POST", "/webhooks/whatsapp", z, "", sign(z), "", 200)
	if strings.Contains(req("GET", messages, "", sa, "", "", 200).Body.String(), "After disable") {
		t.Fatal("disabled route accepted")
	}
}
