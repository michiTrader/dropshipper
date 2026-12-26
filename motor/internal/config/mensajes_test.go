package config

import (
	"strings"
	"testing"
	"time"
)

func TestMensajesDefaultsAndRender(t *testing.T) {
	n := DefaultNegocio()
	if n.Mensajes.PedidoConfirmado == "" || n.Mensajes.PagoRecibido == "" {
		t.Fatalf("faltan mensajes por defecto: %+v", n.Mensajes)
	}
	got := n.Mensajes.PedidoConfirmadoTexto("Ana", "Gomitas")
	if !strings.Contains(got, "¡Hola, Ana!") || !strings.Contains(got, "Gomitas") {
		t.Fatalf("confirmado con nombre: %q", got)
	}
	if got := n.Mensajes.PedidoConfirmadoTexto("", "Gomitas"); !strings.HasPrefix(got, "¡Hola!") || strings.Contains(got, "Hola,") {
		t.Fatalf("confirmado sin nombre: %q", got)
	}
	if got := n.Mensajes.PagoRecibidoTexto("$20.000"); !strings.Contains(got, "$20.000") || !strings.Contains(got, "Recibimos tu pago") {
		t.Fatalf("pago recibido: %q", got)
	}
	custom := MensajesConf{PedidoConfirmado: "Listo {nombre}, tu {producto} va en camino.", PagoRecibido: "Pago de {monto} confirmado."}
	if got := custom.PedidoConfirmadoTexto("Luis", "Gomitas"); got != "Listo Luis, tu Gomitas va en camino." {
		t.Fatalf("plantilla propia: %q", got)
	}
}

func TestMensajesValidation(t *testing.T) {
	ok := MensajesConf{PedidoConfirmado: "Hola {nombre}, tu {producto} listo", PagoRecibido: "Pago de {monto}"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []MensajesConf{
		{PedidoConfirmado: "Hola {precio}", PagoRecibido: "Pago {monto}"},
		{PedidoConfirmado: "Hola", PagoRecibido: "Pago {guia}"},
		{PedidoConfirmado: "", PagoRecibido: "Pago {monto}"},
		{PedidoConfirmado: strings.Repeat("a", MaxMensaje+1), PagoRecibido: "Pago {monto}"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("aceptó un mensaje inválido: %+v", bad)
		}
	}
}

func TestSeguimientoHorario(t *testing.T) {
	at := func(localHour int) time.Time {
		return time.Date(2026, 1, 15, localHour+5, 30, 0, 0, time.UTC)
	}
	any := Conversacion{SeguimientoHoraInicio: 0, SeguimientoHoraFin: 24}
	for _, h := range []int{0, 6, 12, 23} {
		if !any.WithinSeguimientoHours(at(h)) {
			t.Errorf("0 a 24 debe permitir todo (hora %d)", h)
		}
	}
	day := Conversacion{SeguimientoHoraInicio: 8, SeguimientoHoraFin: 20}
	if !day.WithinSeguimientoHours(at(9)) || !day.WithinSeguimientoHours(at(8)) {
		t.Error("la mañana debía estar permitida")
	}
	if day.WithinSeguimientoHours(at(20)) || day.WithinSeguimientoHours(at(21)) || day.WithinSeguimientoHours(at(3)) {
		t.Error("fuera del horario no debía enviarse")
	}
	night := Conversacion{SeguimientoHoraInicio: 22, SeguimientoHoraFin: 6}
	if !night.WithinSeguimientoHours(at(23)) || !night.WithinSeguimientoHours(at(2)) || night.WithinSeguimientoHours(at(12)) {
		t.Error("ventana que cruza la medianoche mal evaluada")
	}
	var c Conversacion
	if c.SeguimientoCuerpo() != DefaultMensajeSeguimiento {
		t.Errorf("cuerpo por defecto: %q", c.SeguimientoCuerpo())
	}
	c.SeguimientoTexto = "  ¿Te ayudo con tu pedido? "
	if c.SeguimientoCuerpo() != "¿Te ayudo con tu pedido?" {
		t.Errorf("cuerpo propio: %q", c.SeguimientoCuerpo())
	}
	conv := Conversacion{SeguimientoHoraInicio: 5, SeguimientoHoraFin: 5}
	normalizeSeguimiento(&conv)
	if conv.SeguimientoHoraInicio != 0 || conv.SeguimientoHoraFin != 24 {
		t.Errorf("ventana inválida debía quedar en todo el día: %+v", conv)
	}
}
