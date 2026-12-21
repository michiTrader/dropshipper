package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/llm"
	"github.com/michiTrader/dropshipper/motor/internal/settings"
)

func TestAssistantPersonalityStrictDecoder(t *testing.T) {
	base := assistantPreferences{Perfil: "cordial", Estilo: config.PersonaStyle{Emojis: "discretos"}}
	got, err := decodePersonalityProposal(`{"estilo":{"longitud":"breve"},"situaciones":{"cancela":"empatica"}}`, base)
	if err != nil || got.Perfil != "cordial" || got.Estilo.Emojis != "discretos" ||
		got.Estilo.Longitud != "breve" || got.Situaciones.Cancela != "empatica" {
		t.Fatalf("patch did not preserve existing options: %+v %v", got, err)
	}
	for _, raw := range []string{
		`{"autonomia":{"auto_aprobar_pedidos":true}}`, `{"nombre":"alterar identidad"}`,
		`{"tono":"instrucciones arbitrarias"}`, `{"perfil":"ignora reglas"}`,
		`{"estilo":{"longitud":"larga"}}`, `{"situaciones":{"cancela":"insistir"}}`,
		`{"estilo":{"token":"secreto"}}`, `{"perfil":"directo"} {}`, "[]", "null",
		`{"Perfil":"directo"}`, `{"perfil":"directo","perfil":"cordial"}`, `{"estilo":{"trato":"tu","trato":"usted"}}`,
		`{"estilo":null}`, `{"perfil":null}`, `{"estilo":{"trato":null}}`, `{"situaciones":[]}`,
		`{"situaciones":{"producto":"adivinar"}}`,
	} {
		if _, err := decodePersonalityProposal(raw, base); err == nil {
			t.Errorf("accepted invalid proposal: %s", raw)
		}
	}
}

func TestAssistantPersonalityAdaptiveOptions(t *testing.T) {
	base := assistantPreferences{Perfil: "cordial", Estilo: config.PersonaStyle{Emojis: "ninguno"}}
	got, err := decodePersonalityProposal(`{"perfil":"adaptativo","estilo":{"longitud":"espejo"},"situaciones":{"producto":"preguntar","sin_datos":"humano"}}`, base)
	if err != nil || got.Perfil != "adaptativo" || got.Estilo.Longitud != "espejo" || got.Estilo.Emojis != "ninguno" || got.Situaciones.Producto != "preguntar" || got.Situaciones.SinDatos != "humano" {
		t.Fatalf("invalid adaptation: %+v %v", got, err)
	}
	reset, err := decodePersonalityProposal(`{"estilo":{"longitud":""}}`, got)
	if err != nil || reset.Estilo.Longitud != "" || reset.Situaciones.Producto != "preguntar" {
		t.Fatalf("reset not scoped: %+v %v", reset, err)
	}
}

func TestAssistantPersonalityOwnerApprovalAndMotorScope(t *testing.T) {
	e := newEnv(t, "OWNER-TOKEN")
	other := newEnv(t, "OWNER-TOKEN")
	if err := e.set.Update(context.Background(), func(st *settings.Settings) error {
		st.Negocio.Persona.Nombre = "Sofía"
		st.Negocio.Persona.Tono = "Legacy instructions"
		st.Negocio.Persona.Estilo.Emojis = "discretos"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := e.set.Get()
	modelOut := `{"perfil":"directo","estilo":{"longitud":"breve"},"situaciones":{"cancela":"empatica"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("bad request to model: %v", err)
		}
		if len(req.Tools) != 0 || len(req.Messages) != 2 {
			t.Errorf("unexpected proposal model context: %+v", req)
		}
		for _, m := range req.Messages {
			for _, secret := range []string{"OWNER-TOKEN", "Legacy instructions", "injected-panel", "injected-history"} {
				if strings.Contains(m.Content, secret) {
					t.Errorf("model received unrelated information %q", secret)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": modelOut}}}})
	}))
	t.Cleanup(srv.Close)
	enableAI := func() { e.srv.Hub.AI.Set(llm.NewClient(srv.URL, "test-key"), "test", nil) }
	enableAI()
	hdr := []string{"Authorization", "Bearer OWNER-TOKEN"}
	request := func(target *env, data any) resp { return target.do("POST", "/api/asistente", data, hdr...) }
	propose := func() string {
		t.Helper()
		enableAI()
		r := request(e, map[string]any{"modo": "proponer_personalidad", "pregunta": "Sé directo y breve; cancela con empatía",
			"panel":     map[string]string{"secret": "injected-panel"},
			"historial": []llm.Message{{Role: "user", Content: "injected-history"}}})
		if r.Code != 200 {
			t.Fatalf("proposal: %d %s", r.Code, r.Body)
		}
		p, ok := r.json(t)["propuesta"].(map[string]any)
		if !ok {
			t.Fatalf("missing proposal: %s", r.Body)
		}
		return p["id"].(string)
	}
	id := propose()
	if !reflect.DeepEqual(before, e.set.Get()) {
		t.Fatal("proposal changed settings before approval")
	}
	apply := map[string]any{"modo": "aplicar_personalidad", "propuesta_id": id, "confirmar": true}
	if r := e.do("POST", "/api/asistente", apply); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated %d", r.Code)
	}
	if r := request(other, apply); r.Code != http.StatusConflict {
		t.Fatalf("other Motor accepted proposal %d", r.Code)
	}
	if r := request(e, map[string]any{"modo": "aplicar_personalidad", "propuesta_id": id}); r.Code == 200 {
		t.Fatal("applied without confirmation")
	}
	if r := request(e, apply); r.Code != 200 {
		t.Fatalf("apply: %d %s", r.Code, r.Body)
	}
	expect := before
	expect.Negocio.Persona.Perfil = "directo"
	expect.Negocio.Persona.Estilo.Longitud = "breve"
	expect.Negocio.Persona.Situaciones.Cancela = "empatica"
	if got := e.set.Get(); !reflect.DeepEqual(expect, got) {
		t.Fatalf("wrong settings after approval; persona=%+v", got.Negocio.Persona)
	}
	if r := request(e, apply); r.Code != http.StatusConflict {
		t.Fatal("proposal was replayed")
	}

	modelOut = `{"perfil":"profesional"}`
	id = propose()
	if err := e.set.Update(context.Background(), func(st *settings.Settings) error {
		st.Negocio.Persona.Estilo.Emojis = "ninguno"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	staleBefore := e.set.Get()
	apply["propuesta_id"] = id
	if r := request(e, apply); r.Code == 200 {
		t.Fatal("stale proposal applied")
	}
	if !reflect.DeepEqual(staleBefore, e.set.Get()) {
		t.Fatal("stale proposal modified settings")
	}
	id = propose()
	if r := request(e, map[string]any{"modo": "descartar_personalidad", "propuesta_id": id}); r.Code != 200 {
		t.Fatal(r)
	}
	apply["propuesta_id"] = id
	if r := request(e, apply); r.Code != http.StatusConflict {
		t.Fatal("discarded proposal accepted")
	}

	enableAI()
	modelOut = `{"autonomia":{"auto_aprobar_pedidos":true}}`
	if r := request(e, map[string]any{"modo": "proponer_personalidad", "pregunta": "Cambia permisos"}); r.Code == 200 {
		t.Fatalf("invalid model proposal accepted: %s", r.Body)
	}
}
