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
	// Fixed replies the engine sends without asking the AI.
	DefaultPreguntaProducto  = "¿Qué producto estás buscando?"
	DefaultSinVideo          = "Por ahora no tengo un video de ese producto disponible para enviarte."
	DefaultPrecioSinProducto = "Con gusto te ayudo con el precio. ¿Qué producto te interesa?"
	DefaultAyuda             = "¿En qué te puedo ayudar?"
	DefaultComoEstas         = "Bien, gracias por preguntar 😊 ¿Y tú?"
	DefaultObjecionPrecio    = "Entiendo. Puedes tomarte tu tiempo para decidir si se ajusta a tu presupuesto."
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
	// Fixed replies: sent as-is (without asking the AI) when the engine answers by itself.
	PreguntaProducto  string `yaml:"pregunta_producto" json:"pregunta_producto"`
	SinVideo          string `yaml:"sin_video" json:"sin_video"`
	PrecioSinProducto string `yaml:"precio_sin_producto" json:"precio_sin_producto"`
	Ayuda             string `yaml:"ayuda" json:"ayuda"`
	ComoEstas         string `yaml:"como_estas" json:"como_estas"`
	ObjecionPrecio    string `yaml:"objecion_precio" json:"objecion_precio"`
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
	for _, fixed := range []struct {
		dst *string
		def string
	}{
		{&m.PreguntaProducto, DefaultPreguntaProducto},
		{&m.SinVideo, DefaultSinVideo},
		{&m.PrecioSinProducto, DefaultPrecioSinProducto},
		{&m.Ayuda, DefaultAyuda},
		{&m.ComoEstas, DefaultComoEstas},
		{&m.ObjecionPrecio, DefaultObjecionPrecio},
	} {
		*fixed.dst = NormalizeMensaje(*fixed.dst)
		if *fixed.dst == "" {
			*fixed.dst = fixed.def
		}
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
	if err := check("pago_recibido", m.PagoRecibido, mensajePlaceholders["pago_recibido"], "{monto}"); err != nil {
		return err
	}
	// Fixed replies are sent exactly as written. Empty means "use the default",
	// which normalizeMensajes fills when the settings are saved or loaded.
	for _, f := range []struct{ label, text string }{
		{"la pregunta cuando falta el producto", m.PreguntaProducto},
		{"el aviso de video no disponible", m.SinVideo},
		{"la respuesta de precio sin producto", m.PrecioSinProducto},
		{"la respuesta al saludo", m.Ayuda},
		{"la respuesta a «¿cómo estás?»", m.ComoEstas},
		{"la respuesta a la objeción de precio", m.ObjecionPrecio},
	} {
		if strings.TrimSpace(f.text) == "" {
			continue
		}
		if len([]rune(f.text)) > MaxMensaje {
			return fmt.Errorf("el texto de %s no puede superar %d caracteres", f.label, MaxMensaje)
		}
		if match := tokenRe.FindStringSubmatch(f.text); match != nil {
			return fmt.Errorf("el texto de %s no admite datos entre llaves ({%s}): se envía tal cual", f.label, match[1])
		}
	}
	return nil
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

func mensajeFijo(value, def string) string {
	if t := strings.TrimSpace(value); t != "" {
		return t
	}
	return def
}

// The Texto methods return the owner's fixed reply or the default one when
// the stored value is empty (older settings files, zero-value configs).

func (m MensajesConf) PreguntaProductoTexto() string {
	return mensajeFijo(m.PreguntaProducto, DefaultPreguntaProducto)
}

func (m MensajesConf) SinVideoTexto() string { return mensajeFijo(m.SinVideo, DefaultSinVideo) }

func (m MensajesConf) PrecioSinProductoTexto() string {
	return mensajeFijo(m.PrecioSinProducto, DefaultPrecioSinProducto)
}

func (m MensajesConf) AyudaTexto() string { return mensajeFijo(m.Ayuda, DefaultAyuda) }

func (m MensajesConf) ComoEstasTexto() string { return mensajeFijo(m.ComoEstas, DefaultComoEstas) }

func (m MensajesConf) ObjecionPrecioTexto() string {
	return mensajeFijo(m.ObjecionPrecio, DefaultObjecionPrecio)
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
