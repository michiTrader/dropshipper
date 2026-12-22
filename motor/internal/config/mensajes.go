package config

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Default customer messages. The engine uses them when the owner does not edit
// the template; the braces mark the values it replaces.
const (
	DefaultMensajeSeguimiento      = "Hola, ¿sigues interesado o te quedó alguna duda?"
	DefaultMensajePedidoConfirmado = "¡Hola, {nombre}! ✅ Tu pedido de {producto} quedó confirmado y ya está en preparación. Te enviamos la guía por aquí apenas salga 📦"
	DefaultMensajePagoRecibido     = "Recibimos tu pago de $" + "{monto}. Te avisamos por aquí cuando el pedido salga con la guía."
	// MaxMensaje caps an owner-edited automatic message.
	MaxMensaje = 500
	// MaxSeguimientoTexto caps the reminder text.
	MaxSeguimientoTexto = 300
)

// MensajesConf holds the owner-editable texts of the automatic messages.
type MensajesConf struct {
	// PedidoConfirmado: sent when the owner approves the order. {nombre} {producto}
	PedidoConfirmado string `yaml:"pedido_confirmado" json:"pedido_confirmado"`
	// PagoRecibido: sent when the advance payment is confirmed. {monto}
	PagoRecibido string `yaml:"pago_recibido" json:"pago_recibido"`
}

var tokenRe = regexp.MustCompile("\\{([a-z_]+)\\}")

var mensajePlaceholders = map[string]map[string]bool{
	"pedido_confirmado": {"nombre": true, "producto": true},
	"pago_recibido":     {"monto": true},
}

// NormalizeMensaje cleans an owner-edited message: one line-ending style, no
// control characters and a length cap.
func NormalizeMensaje(raw string) string {
	text := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	text = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	if r := []rune(text); len(r) > MaxMensaje {
		text = string(r[:MaxMensaje])
	}
	return strings.TrimSpace(text)
}

func normalizeMensajes(m *MensajesConf) {
	m.PedidoConfirmado = NormalizeMensaje(m.PedidoConfirmado)
	m.PagoRecibido = NormalizeMensaje(m.PagoRecibido)
	if m.PedidoConfirmado == "" {
		m.PedidoConfirmado = DefaultMensajePedidoConfirmado
	}
	if m.PagoRecibido == "" {
		m.PagoRecibido = DefaultMensajePagoRecibido
	}
}

// Validate rejects empty texts, over-long texts and placeholders that do not
// exist for that message.
func (m MensajesConf) Validate() error {
	check := func(kind, text string, allowed map[string]bool, names string) error {
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("el mensaje %s no puede quedar vacío", kind)
		}
		if len([]rune(text)) > MaxMensaje {
			return fmt.Errorf("el mensaje %s supera %d caracteres", kind, MaxMensaje)
		}
		for _, match := range tokenRe.FindAllStringSubmatch(text, -1) {
			if !allowed[match[1]] {
				return fmt.Errorf("el mensaje %s usa {%s}, que no existe; solo puedes usar %s", kind, match[1], names)
			}
		}
		return nil
	}
	if err := check("pedido_confirmado", m.PedidoConfirmado, mensajePlaceholders["pedido_confirmado"], "{nombre} y {producto}"); err != nil {
		return err
	}
	return check("pago_recibido", m.PagoRecibido, mensajePlaceholders["pago_recibido"], "{monto}")
}

// PedidoConfirmadoTexto renders the approval message; without a name the
// greeting stays clean ("¡Hola!" instead of "¡Hola, !").
func (m MensajesConf) PedidoConfirmadoTexto(nombre, producto string) string {
	tpl := m.PedidoConfirmado
	if strings.TrimSpace(tpl) == "" {
		tpl = DefaultMensajePedidoConfirmado
	}
	out := tokenRe.ReplaceAllStringFunc(tpl, func(tok string) string {
		switch tok {
		case "{nombre}":
			return strings.TrimSpace(nombre)
		case "{producto}":
			return strings.TrimSpace(producto)
		}
		return tok
	})
	out = strings.ReplaceAll(out, "¡Hola, !", "¡Hola!")
	for strings.Contains(out, "  ") {
		out = strings.ReplaceAll(out, "  ", " ")
	}
	return strings.TrimSpace(out)
}

// PagoRecibidoTexto renders the payment-confirmed message.
func (m MensajesConf) PagoRecibidoTexto(monto string) string {
	tpl := m.PagoRecibido
	if strings.TrimSpace(tpl) == "" {
		tpl = DefaultMensajePagoRecibido
	}
	return strings.TrimSpace(strings.ReplaceAll(tpl, "{monto}", strings.TrimSpace(monto)))
}

func normalizeSeguimiento(c *Conversacion) {
	c.SeguimientoTexto = strings.TrimSpace(c.SeguimientoTexto)
	if r := []rune(c.SeguimientoTexto); len(r) > MaxSeguimientoTexto {
		c.SeguimientoTexto = strings.TrimSpace(string(r[:MaxSeguimientoTexto]))
	}
	if c.SeguimientoHoraInicio < 0 {
		c.SeguimientoHoraInicio = 0
	}
	if c.SeguimientoHoraInicio > 24 {
		c.SeguimientoHoraInicio = 24
	}
	if c.SeguimientoHoraFin <= 0 || c.SeguimientoHoraFin > 24 {
		c.SeguimientoHoraFin = 24
	}
	if c.SeguimientoHoraInicio == c.SeguimientoHoraFin {
		c.SeguimientoHoraInicio, c.SeguimientoHoraFin = 0, 24
	}
}

// SeguimientoCuerpo returns the reminder text: the owner's wording or the
// default one.
func (c Conversacion) SeguimientoCuerpo() string {
	if t := strings.TrimSpace(c.SeguimientoTexto); t != "" {
		return t
	}
	return DefaultMensajeSeguimiento
}

// WithinSeguimientoHours reports whether t (in Colombian time) falls inside the
// allowed reminder window. 0 to 24 means any time; a window crossing midnight
// (22 to 6) is supported.
func (c Conversacion) WithinSeguimientoHours(t time.Time) bool {
	ini, fin := c.SeguimientoHoraInicio, c.SeguimientoHoraFin
	if ini == 0 && fin == 24 || ini == fin {
		return true
	}
	h := t.In(time.FixedZone("COT", -5*3600)).Hour()
	if ini < fin {
		return h >= ini && h < fin
	}
	return h >= ini || h < fin
}
