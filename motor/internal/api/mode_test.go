package api

import (
	"strings"
	"testing"
)

// The reply mode is a business setting: automatic by default, switchable from
// the panel, and never overridable while the server forces manual assistance.
func TestReplyModeSetting(t *testing.T) {
	e := newEnv(t, "")
	if r := e.do("GET", "/api/estado", nil); r.Code != 200 || strings.Contains(r.Body, `"modo_manual_nube":true`) {
		t.Fatalf("automatic replies must be the default: %d %s", r.Code, r.Body)
	}
	// Manual assistance refuses automatic approvals and automatic follow-up.
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{
		"conversacion": map[string]any{"modo_manual_asistido": true},
		"autonomia":    map[string]any{"auto_aprobar_pedidos": true},
	}); r.Code < 400 || !strings.Contains(r.Body, "manual") {
		t.Fatalf("manual mode must refuse automatic approval: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{
		"conversacion": map[string]any{"modo_manual_asistido": true},
	}); r.Code != 200 {
		t.Fatalf("switch to manual: %d %s", r.Code, r.Body)
	}
	if !e.set.Get().Negocio.Conversacion.ModoManualAsistido || !e.srv.Engine.Manual() {
		t.Fatal("manual mode not applied at runtime")
	}

	// Switching back to automatic hands the paused real chats to the AI.
	const phone = "573001112233"
	if _, err := e.srv.Store.EnsureContact(t.Context(), phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	if err := e.srv.Store.SetAIPaused(t.Context(), phone, true); err != nil {
		t.Fatal(err)
	}
	r := e.do("PUT", "/api/ajustes/negocio", map[string]any{
		"conversacion": map[string]any{"modo_manual_asistido": false},
	})
	if r.Code != 200 || !strings.Contains(r.Body, `"chats_devueltos":1`) {
		t.Fatalf("switch to automatic: %d %s", r.Code, r.Body)
	}
	c, err := e.srv.Store.GetContact(t.Context(), phone)
	if err != nil || c.AIPaused {
		t.Fatalf("paused chat not returned to the AI: %+v %v", c, err)
	}

	// The server startup guard wins over the panel.
	e.srv.Engine.ManualOnly = true
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{
		"conversacion": map[string]any{"modo_manual_asistido": false},
	}); r.Code < 400 {
		t.Fatalf("startup guard must refuse automatic replies: %d %s", r.Code, r.Body)
	}
}
