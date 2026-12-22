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

func TestAssistantOrderDataStrictDecoder(t *testing.T) {
	base := assistantOrderData{NombreCompleto: false, Departamento: "auto", Barrio: "auto", PedirCorreo: false, Formato: "lista"}
	got, err := decodeOrderDataProposal("{\"nombre_completo\":true,\"formato\":\"pasos\"}", base)
	if err != nil || !got.NombreCompleto || got.Formato != "pasos" || got.Departamento != "auto" || got.Barrio != "auto" || got.PedirCorreo {
		t.Fatalf("patch did not preserve options: %+v %v", got, err)
	}
	reset, err := decodeOrderDataProposal("{\"departamento\":\"\",\"barrio\":\"\"}", assistantOrderData{Departamento: "siempre", Barrio: "siempre", Formato: "lista"})
	if err != nil || reset.Departamento != "auto" || reset.Barrio != "auto" {
		t.Fatalf("reset: %+v %v", reset, err)
	}
	for _, raw := range []string{
		"{\"correo_generico\":\"x@y.com\"}", "{\"precio\":100}", "{\"departamento\":\"otro\"}", "{\"barrio\":\"raro\"}", "{\"formato\":\"otro\"}",
		"{\"nombre_completo\":\"si\"}", "{\"pedir_correo\":1}", "{\"nombre_completo\":null}", "{\"Nombre_Completo\":true}",
		"{\"formato\":\"lista\",\"formato\":\"pasos\"}", "[]", "null", "{} {}", "{\"formato\":\"lista\",\"otro\":1}",
	} {
		if _, err := decodeOrderDataProposal(raw, base); err == nil {
			t.Errorf("accepted invalid proposal: %s", raw)
		}
	}
}

func TestAssistantOrderDataOwnerApproval(t *testing.T) {
	e := newEnv(t, "OWNER-TOKEN")
	other := newEnv(t, "OWNER-TOKEN")
	if err := e.set.Update(context.Background(), func(st *settings.Settings) error {
		st.Negocio.Pedidos.CorreoGenerico = "pedidos@tienda.com"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := e.set.Get()
	modelOut := "{\"nombre_completo\":true,\"barrio\":\"siempre\",\"formato\":\"pasos\"}"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("bad request to model: %v", err)
		}
		if len(req.Tools) != 0 || len(req.Messages) != 2 {
			t.Errorf("unexpected proposal model context: %+v", req)
		}
		for _, m := range req.Messages {
			for _, secret := range []string{"OWNER-TOKEN", "injected-panel", "injected-history"} {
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
		r := request(e, map[string]any{"modo": "proponer_datos_pedido", "pregunta": "Pide nombre y apellido, barrio siempre y por pasos",
			"panel": map[string]string{"secret": "injected-panel"}, "historial": []llm.Message{{Role: "user", Content: "injected-history"}}})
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
	apply := map[string]any{"modo": "aplicar_datos_pedido", "propuesta_id": id, "confirmar": true}
	if r := e.do("POST", "/api/asistente", apply); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated %d", r.Code)
	}
	if r := request(other, apply); r.Code != http.StatusConflict {
		t.Fatalf("other Motor accepted proposal %d", r.Code)
	}
	if r := request(e, map[string]any{"modo": "aplicar_datos_pedido", "propuesta_id": id}); r.Code == 200 {
		t.Fatal("applied without confirmation")
	}
	if r := request(e, apply); r.Code != 200 {
		t.Fatalf("apply: %d %s", r.Code, r.Body)
	}
	got := e.set.Get().Negocio.Pedidos
	if !got.NombreCompleto || got.Barrio != config.PedidoBarrioSiempre || got.Formato != config.PedidoFormatoPasos || got.CorreoGenerico != "pedidos@tienda.com" || got.Departamento != config.PedidoDepartamentoAuto {
		t.Fatalf("policy after approval: %+v", got)
	}
	if r := request(e, apply); r.Code != http.StatusConflict {
		t.Fatal("proposal was replayed")
	}
	if r := e.do("POST", "/api/ajustes/pedidos/deshacer", nil, hdr...); r.Code != 200 {
		t.Fatalf("undo: %d %s", r.Code, r.Body)
	}
	if back := e.set.Get().Negocio.Pedidos; back.NombreCompleto || back.Barrio != config.PedidoBarrioAuto || back.Formato != config.PedidoFormatoLista || back.CorreoGenerico != "pedidos@tienda.com" {
		t.Fatalf("undo restored wrong policy: %+v", back)
	}
	modelOut = "{\"formato\":\"pasos\"}"
	id = propose()
	if err := e.set.Update(context.Background(), func(st *settings.Settings) error {
		st.Negocio.Pedidos.Barrio = config.PedidoBarrioNunca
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
	if r := request(e, map[string]any{"modo": "descartar_datos_pedido", "propuesta_id": id}); r.Code != 200 {
		t.Fatal(r)
	}
	apply["propuesta_id"] = id
	if r := request(e, apply); r.Code != http.StatusConflict {
		t.Fatal("discarded proposal accepted")
	}
	enableAI()
	modelOut = "{\"correo_generico\":\"otro@tienda.com\"}"
	if r := request(e, map[string]any{"modo": "proponer_datos_pedido", "pregunta": "Cambia el correo genérico"}); r.Code == 200 {
		t.Fatalf("invalid model proposal accepted: %s", r.Body)
	}
	enableAI()
	modelOut = "{}"
	if r := request(e, map[string]any{"modo": "proponer_datos_pedido", "pregunta": "Nada"}); r.Code != 200 || strings.Contains(r.Body, "\"propuesta\"") {
		t.Fatalf("sin cambios debía responder sin propuesta: %d %s", r.Code, r.Body)
	}
}
