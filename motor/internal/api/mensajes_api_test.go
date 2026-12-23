package api

import (
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/config"
)

func TestFixedMessagesEditableFromPanel(t *testing.T) {
	e := newEnv(t, "")
	r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"mensajes": map[string]any{
		"pedido_confirmado": "Hola {nombre}, tu {producto} va en camino.",
		"pago_recibido":     "Pago de {monto} recibido.",
		"pregunta_producto": "¡Hola! ¿Cuál de nuestros productos te interesa?",
		"ayuda":             "Dime, ¿en qué te ayudo?",
	}})
	if r.Code != 200 {
		t.Fatalf("guardar respuestas fijas: %d %s", r.Code, r.Body)
	}
	got := e.set.Get().Negocio.Mensajes
	if got.PreguntaProducto != "¡Hola! ¿Cuál de nuestros productos te interesa?" || got.Ayuda != "Dime, ¿en qué te ayudo?" {
		t.Fatalf("no se guardaron las respuestas fijas: %+v", got)
	}
	if got.SinVideo != config.DefaultSinVideo || got.ComoEstas != config.DefaultComoEstas {
		t.Fatalf("las respuestas no tocadas deben conservar su texto: %+v", got)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"mensajes": map[string]any{"pregunta_producto": "Hola {producto}"}}); r.Code < 400 || !strings.Contains(r.Body, "llaves") {
		t.Fatalf("las llaves en respuestas fijas debían rechazarse: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/ajustes/negocio", map[string]any{"mensajes": map[string]any{"pregunta_producto": ""}}); r.Code != 200 {
		t.Fatalf("vaciar una respuesta fija: %d %s", r.Code, r.Body)
	}
	if got := e.set.Get().Negocio.Mensajes; got.PreguntaProducto != config.DefaultPreguntaProducto {
		t.Fatalf("vaciar debe volver al texto recomendado: %+v", got)
	}
}
