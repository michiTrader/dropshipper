package config

import (
	"strings"
	"testing"
)

func TestMensajesFijosDefaultsNormalizeAndFallback(t *testing.T) {
	n := DefaultNegocio()
	m := n.Mensajes
	if m.PreguntaProducto != DefaultPreguntaProducto || m.SinVideo != DefaultSinVideo ||
		m.PrecioSinProducto != DefaultPrecioSinProducto || m.Ayuda != DefaultAyuda ||
		m.ComoEstas != DefaultComoEstas || m.ObjecionPrecio != DefaultObjecionPrecio {
		t.Fatalf("faltan respuestas fijas por defecto: %+v", m)
	}
	var empty MensajesConf
	if empty.PreguntaProductoTexto() != DefaultPreguntaProducto || empty.SinVideoTexto() != DefaultSinVideo ||
		empty.PrecioSinProductoTexto() != DefaultPrecioSinProducto || empty.AyudaTexto() != DefaultAyuda ||
		empty.ComoEstasTexto() != DefaultComoEstas || empty.ObjecionPrecioTexto() != DefaultObjecionPrecio {
		t.Fatal("un texto vacío debe resolverse al predeterminado")
	}
	custom := MensajesConf{
		PreguntaProducto:  "  ¡Hola! ¿Cuál producto buscas?  ",
		SinVideo:          "Todavía no tenemos video de ese producto.",
		PrecioSinProducto: "Claro, ¿de qué producto quieres el precio?",
		Ayuda:             "Dime, ¿qué necesitas?",
		ComoEstas:         "Muy bien, gracias. ¿Y tú?",
		ObjecionPrecio:    "Lo entiendo. Tómate tu tiempo.",
	}
	if custom.PreguntaProductoTexto() != "¡Hola! ¿Cuál producto buscas?" {
		t.Fatalf("pregunta propia: %q", custom.PreguntaProductoTexto())
	}
	if custom.SinVideoTexto() != "Todavía no tenemos video de ese producto." ||
		custom.PrecioSinProductoTexto() != "Claro, ¿de qué producto quieres el precio?" ||
		custom.AyudaTexto() != "Dime, ¿qué necesitas?" ||
		custom.ComoEstasTexto() != "Muy bien, gracias. ¿Y tú?" ||
		custom.ObjecionPrecioTexto() != "Lo entiendo. Tómate tu tiempo." {
		t.Fatal("no se respetaron los textos propios")
	}
	// ApplyDefaults normalizes and fills what the owner left empty.
	pending := Negocio{Mensajes: MensajesConf{PreguntaProducto: "  texto propio  "}}
	pending.ApplyDefaults()
	if pending.Mensajes.PreguntaProducto != "texto propio" || pending.Mensajes.Ayuda != DefaultAyuda {
		t.Fatalf("normalización: %+v", pending.Mensajes)
	}
}

func TestMensajesFijosValidation(t *testing.T) {
	ok := MensajesConf{
		PedidoConfirmado: "Hola", PagoRecibido: "Pago {monto}",
		PreguntaProducto: "¡Hola! ¿Qué producto buscas?",
		Ayuda:            "",
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("un texto vacío debe permitirse (usa el predeterminado): %v", err)
	}
	for _, bad := range []MensajesConf{
		{PedidoConfirmado: "Hola", PagoRecibido: "Pago {monto}", PreguntaProducto: "Hola {producto}"},
		{PedidoConfirmado: "Hola", PagoRecibido: "Pago {monto}", SinVideo: strings.Repeat("a", MaxMensaje+1)},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("aceptó una respuesta fija inválida: %+v", bad)
		}
	}
}
