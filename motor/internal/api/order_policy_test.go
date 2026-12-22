package api

import (
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/config"
)

func TestOrderPolicySettings(t *testing.T) {
	e := newEnv(t, "")
	if got := e.set.Get().Negocio.Pedidos; got.Formato != config.PedidoFormatoLista || got.Departamento != config.PedidoDepartamentoAuto || got.Barrio != config.PedidoBarrioAuto {
		t.Fatalf("política por defecto: %+v", got)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"pedidos": map[string]any{"correo_generico": "no-es-correo"}}); r.Code < 400 {
		t.Fatalf("correo genérico inválido aceptado: %d %s", r.Code, r.Body)
	}
	r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"pedidos": map[string]any{
		"correo_generico": "pedidos@tienda.com",
		"nombre_completo": true,
		"departamento":    config.PedidoDepartamentoSiempre,
		"barrio":          config.PedidoBarrioSiempre,
		"pedir_correo":    false,
		"formato":         config.PedidoFormatoPasos,
	}})
	if r.Code != 200 {
		t.Fatalf("guardar política: %d %s", r.Code, r.Body)
	}
	got := e.set.Get().Negocio.Pedidos
	if got.CorreoGenerico != "pedidos@tienda.com" || !got.NombreCompleto || got.Departamento != config.PedidoDepartamentoSiempre || got.Barrio != config.PedidoBarrioSiempre || got.Formato != config.PedidoFormatoPasos {
		t.Fatalf("política guardada: %+v", got)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"pedidos": map[string]any{"correo_generico": "otro@tienda.com"}}); r.Code != 200 {
		t.Fatalf("guardar correo: %d %s", r.Code, r.Body)
	}
	if got := e.set.Get().Negocio.Pedidos; got.CorreoGenerico != "otro@tienda.com" || got.Formato != config.PedidoFormatoPasos {
		t.Fatalf("el guardado parcial perdió la política: %+v", got)
	}
	view := e.do("GET", "/api/ajustes", nil)
	if view.Code != 200 || !strings.Contains(view.Body, "\"formato\":\"pasos\"") {
		t.Fatalf("la API no devuelve la política: %s", view.Body)
	}
}
