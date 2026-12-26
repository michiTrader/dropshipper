package api

import (
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/config"
)

func TestOrderPolicyPreviewAndUndo(t *testing.T) {
	e := newEnv(t, "")
	cand := map[string]any{"pedidos": map[string]any{
		"correo_generico": "pedidos@tienda.com",
		"nombre_completo": true,
		"barrio":          "siempre",
	}}
	r := e.do("POST", "/api/ajustes/pedidos/vista-previa", cand)
	if r.Code != 200 {
		t.Fatalf("vista previa: %d %s", r.Code, r.Body)
	}
	out := r.json(t)
	msg, _ := out["mensaje"].(string)
	if !strings.Contains(msg, "Nombre y apellido") || !strings.Contains(msg, "Barrio") || !strings.Contains(msg, "Ciudad") || strings.Contains(msg, "Correo electrónico") {
		t.Fatalf("mensaje de vista previa: %q", msg)
	}
	if _, ok := out["anterior"]; ok {
		t.Fatalf("no debía haber política anterior: %v", out)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", cand); r.Code != 200 {
		t.Fatalf("guardar: %d %s", r.Code, r.Body)
	}
	r = e.do("POST", "/api/ajustes/pedidos/vista-previa", cand)
	if _, ok := r.json(t)["anterior"]; !ok {
		t.Fatalf("debía recordar la política anterior: %s", r.Body)
	}
	if r := e.do("POST", "/api/ajustes/pedidos/deshacer", nil); r.Code != 200 {
		t.Fatalf("deshacer: %d %s", r.Code, r.Body)
	}
	got := e.set.Get().Negocio.Pedidos
	if got.NombreCompleto || got.Barrio != config.PedidoBarrioAuto || got.CorreoGenerico != "" {
		t.Fatalf("no volvió a la política anterior: %+v", got)
	}
	if r := e.do("POST", "/api/ajustes/pedidos/deshacer", nil); r.Code != 200 {
		t.Fatalf("rehacer: %d %s", r.Code, r.Body)
	}
	if got := e.set.Get().Negocio.Pedidos; !got.NombreCompleto || got.Barrio != config.PedidoBarrioSiempre {
		t.Fatalf("no se rehizo: %+v", got)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"pedidos": map[string]any{"formato": "raro"}}); r.Code < 400 || !strings.Contains(r.Body, "formato") {
		t.Fatalf("formato inválido debía rechazarse: %d %s", r.Code, r.Body)
	}
}
