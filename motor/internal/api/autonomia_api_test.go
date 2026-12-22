package api

import (
	"strings"
	"testing"
)

func TestAutoApprovalSimulator(t *testing.T) {
	e := newEnv(t, "")
	p := e.srv.Catalog.Default()
	if p.SKU == "" || len(p.Offers) == 0 {
		t.Fatal("el catálogo de prueba no tiene ofertas")
	}
	p.CostConfirmed = true
	if _, err := e.srv.Catalog.Save(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	offer := p.Offers[0]
	sim := func(city string) map[string]any {
		t.Helper()
		r := e.do("POST", "/api/autonomia/simular", map[string]any{"producto_sku": p.SKU, "oferta_id": offer.ID, "ciudad": city})
		if r.Code != 200 {
			t.Fatalf("simular %s: %d %s", city, r.Code, r.Body)
		}
		return r.json(t)
	}
	ap := sim("Medellín")["aprobacion"].(map[string]any)
	if ap["aprobaria"] != false || !strings.Contains(ap["motivo"].(string), "apagada") {
		t.Fatalf("con la aprobación apagada: %+v", ap)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"autonomia": map[string]any{
		"auto_aprobar_pedidos": true, "auto_espera_minutos": 10, "auto_max_valor": 0,
		"auto_solo_contraentrega": true, "auto_solo_riesgo_normal": true,
	}}); r.Code != 200 {
		t.Fatalf("activar autonomía: %d %s", r.Code, r.Body)
	}
	ap = sim("Medellín")["aprobacion"].(map[string]any)
	if ap["aprobaria"] != true || ap["espera_minutos"] != float64(10) || !strings.Contains(ap["motivo"].(string), "10 minutos") {
		t.Fatalf("Medellín debía aprobarse sola: %+v", ap)
	}
	ap = sim("Leticia")["aprobacion"].(map[string]any)
	if ap["aprobaria"] != false || !strings.Contains(ap["motivo"].(string), "contraentrega") {
		t.Fatalf("Leticia no debía aprobarse sola: %+v", ap)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"autonomia": map[string]any{
		"auto_aprobar_pedidos": true, "auto_espera_minutos": 10, "auto_max_valor": 1000,
		"auto_solo_contraentrega": false, "auto_solo_riesgo_normal": false,
	}}); r.Code != 200 {
		t.Fatalf("límite: %d %s", r.Code, r.Body)
	}
	ap = sim("Medellín")["aprobacion"].(map[string]any)
	if ap["aprobaria"] != false || !strings.Contains(ap["motivo"].(string), "límite") {
		t.Fatalf("debía rechazarse por el límite: %+v", ap)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"mensajes": map[string]any{"pedido_confirmado": "Hola {precio}"}}); r.Code < 400 || !strings.Contains(r.Body, "{precio}") {
		t.Fatalf("token inexistente debía rechazarse: %d %s", r.Code, r.Body)
	}
}
