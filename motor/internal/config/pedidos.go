package config

import (
	"regexp"
	"strings"
)

// Order-data policy values (negocio.pedidos). They are declared options, not
// free text: the panel offers them and the engine only understands these.
const (
	// PedidoFormatoLista asks for every missing field in one short message.
	PedidoFormatoLista = "lista"
	// PedidoFormatoPasos asks one or two fields per message.
	PedidoFormatoPasos = "pasos"

	// PedidoDepartamentoAuto deduces the department from the city (DIVIPOLA).
	PedidoDepartamentoAuto = "auto"
	// PedidoDepartamentoSiempre asks the customer for the department.
	PedidoDepartamentoSiempre = "siempre"

	// PedidoBarrioAuto asks only in cities that have a barrio rule.
	PedidoBarrioAuto = "auto"
	// PedidoBarrioSiempre asks the neighbourhood everywhere.
	PedidoBarrioSiempre = "siempre"
	// PedidoBarrioNunca never asks for the neighbourhood.
	PedidoBarrioNunca = "nunca"
)

// PideCorreo reports whether the seller must ask the customer for an email:
// when the owner chose to, or when there is no generic email to fall back to.
func (p PedidosConf) PideCorreo() bool {
	return p.PedirCorreo || strings.TrimSpace(p.CorreoGenerico) == ""
}

// PideDepartamento reports whether the department is asked instead of deduced.
func (p PedidosConf) PideDepartamento() bool {
	return p.Departamento == PedidoDepartamentoSiempre
}

// Normalize replaces unknown or empty values with the default behaviour, so a
// config written by hand or by an older version never breaks the engine.
func (p *PedidosConf) Normalize() {
	p.CorreoGenerico = strings.TrimSpace(p.CorreoGenerico)
	switch p.Departamento {
	case PedidoDepartamentoSiempre:
	default:
		p.Departamento = PedidoDepartamentoAuto
	}
	switch p.Barrio {
	case PedidoBarrioSiempre, PedidoBarrioNunca:
	default:
		p.Barrio = PedidoBarrioAuto
	}
	switch p.Formato {
	case PedidoFormatoPasos:
	default:
		p.Formato = PedidoFormatoLista
	}
}

// Prompt returns the order-data rules for the seller's system prompt. They are
// generated from the policy so the owner can change them from the panel
// without touching the engine's fixed rules.
func (p PedidosConf) Prompt() string {
	var b strings.Builder
	b.WriteString("# Datos del pedido (política de este negocio)\n")
	b.WriteString("- NO pidas la cédula.\n")
	if p.PideCorreo() {
		b.WriteString("- Sí debes pedir el correo electrónico del cliente: pídelo junto con los demás datos.\n")
	} else {
		b.WriteString("- Tampoco pidas el correo electrónico: el sistema registra el correo genérico de la tienda y el celular es el de WhatsApp.\n")
	}
	b.WriteString("- Después de que el cliente acepte comprar, explica en una frase que los datos sirven para gestionar su envío y ")
	if p.Formato == PedidoFormatoPasos {
		b.WriteString("pide solo los que falten, de a uno o dos por mensaje. ")
	} else {
		b.WriteString("pide en un solo mensaje, en una lista corta con viñetas, todos los datos que falten. ")
	}
	b.WriteString("Guarda cada dato que comparta con guardar_datos_pedido en esa misma respuesta. Haber aceptado comprar no sustituye la confirmación final del resumen, pero tampoco vuelvas a pedirle que confirme la compra: lo que falta es el resumen.\n")
	b.WriteString("- En la etapa de envío pide SOLO los datos que falten: ")
	if p.NombreCompleto {
		b.WriteString("nombre y apellido, ")
	} else {
		b.WriteString("nombre (no hace falta el apellido), ")
	}
	b.WriteString("ciudad y dirección exacta. ")
	if p.PideDepartamento() {
		b.WriteString("Pregunta también el departamento. ")
	} else {
		b.WriteString("El departamento se deduce de la ciudad: no lo preguntes salvo que la herramienta te diga que falta. ")
	}
	switch p.Barrio {
	case PedidoBarrioSiempre:
		b.WriteString("Pregunta también el barrio. ")
	case PedidoBarrioNunca:
		b.WriteString("No preguntes el barrio. ")
	default:
		b.WriteString("El barrio solo se pide si la herramienta lo indica (ciudades con reglas de barrio). ")
	}
	b.WriteString("No repitas datos ya confirmados.\n")
	return b.String()
}

// ReadyPrompt is the extra instruction added to the prompt when the customer
// already accepted buying: it says how to ask for the data.
func (p PedidosConf) ReadyPrompt() string {
	var b strings.Builder
	b.WriteString("El cliente ya expresó que quiere realizar el pedido. Resuelve cualquier duda pendiente y ")
	if p.Formato == PedidoFormatoPasos {
		b.WriteString("pide los datos que falten de a uno o dos por mensaje. ")
	} else {
		b.WriteString("pide en UN SOLO mensaje, con una lista corta de viñetas, todos los datos que falten. ")
	}
	b.WriteString("La dirección puede ser su trabajo, casa de un familiar u otra donde pueda recibirlo; nunca exijas su domicilio. Usa el número de WhatsApp como contacto si es válido; no lo pidas de nuevo sin necesidad. Si expresa desconfianza, detén la toma de datos y tranquilízalo sin presionar.")
	return b.String()
}

// AskInstruction is what the seller tool returns when the draft is
// incomplete: it tells the model which fields to ask and in which format.
func (p PedidosConf) AskInstruction(missing []string) string {
	var b strings.Builder
	b.WriteString("Pide al cliente ")
	if p.Formato == PedidoFormatoPasos {
		b.WriteString("lo que falta de forma gradual, de a uno o dos datos por mensaje")
	} else {
		b.WriteString("en UN SOLO mensaje, con una lista corta de viñetas, todos los datos que faltan")
	}
	b.WriteString(". No pidas documento de identidad")
	if !p.PideCorreo() {
		b.WriteString(" ni correo electrónico, salvo que «correo electrónico» aparezca en la lista de lo que falta")
	}
	b.WriteString(". No exijas su domicilio: puede escoger dónde recibir el pedido. Si expresa desconfianza, no insistas. No vuelvas a preguntarle si quiere hacer el pedido ni le pidas que confirme la compra. Faltan: ")
	b.WriteString(strings.Join(missing, ", "))
	b.WriteString(".")
	return b.String()
}

var pedidosEmailRe = regexp.MustCompile("^[A-Za-z0-9._%+\\-]+@[A-Za-z0-9\\-]+(\\.[A-Za-z0-9\\-]+)*\\.[A-Za-z]{2,}$")

// ValidEmail is a pragmatic syntax check for the emails stored in settings.
func ValidEmail(v string) bool { return pedidosEmailRe.MatchString(strings.TrimSpace(v)) }

// AskList returns the labels of the order data the seller still has to ask
// for, in order. Empty values mean "not known yet" (a new customer). The
// email is only asked when the policy turns the generic one off.
func (p PedidosConf) AskList(name, city, department, address, neighborhood, email string) []string {
	var items []string
	if strings.TrimSpace(name) == "" {
		if p.NombreCompleto {
			items = append(items, "Nombre y apellido")
		} else {
			items = append(items, "Nombre")
		}
	}
	if strings.TrimSpace(city) == "" {
		items = append(items, "Ciudad")
	}
	if strings.TrimSpace(address) == "" {
		items = append(items, "Dirección donde te quede fácil recibirlo")
	}
	if p.PideDepartamento() && strings.TrimSpace(department) == "" {
		items = append(items, "Departamento")
	}
	if p.Barrio == PedidoBarrioSiempre && strings.TrimSpace(neighborhood) == "" {
		items = append(items, "Barrio")
	}
	if p.PideCorreo() && strings.TrimSpace(email) == "" {
		items = append(items, "Correo electrónico")
	}
	return items
}

// AskMessage is the short list the seller sends for the missing data.
func (p PedidosConf) AskMessage(items []string) string {
	return "Para enviarte el pedido necesito estos datos:\n• " + strings.Join(items, "\n• ")
}

// PedidosPreview is what the panel shows before saving a policy: the message
// the seller would send to a customer who has not given any data yet, what
// the engine fills in by itself and a warning when the policy has a gap.
type PedidosPreview struct {
	Mensaje  string   `json:"mensaje"`
	Completa []string `json:"completa"`
	Aviso    string   `json:"aviso"`
}

// Preview renders this policy as the owner sees it in the panel.
func (p PedidosConf) Preview() PedidosPreview {
	prev := PedidosPreview{Mensaje: p.AskMessage(p.AskList("", "", "", "", "", ""))}
	prev.Completa = append(prev.Completa, "celular: el de este WhatsApp")
	if !p.PideDepartamento() {
		prev.Completa = append(prev.Completa, "departamento: se deduce de la ciudad")
	}
	if p.PideCorreo() {
		prev.Completa = append(prev.Completa, "correo: lo pide al cliente")
	} else {
		prev.Completa = append(prev.Completa, "correo: "+strings.TrimSpace(p.CorreoGenerico))
	}
	switch {
	case p.PedirCorreo:
		prev.Aviso = "Sofía pedirá el correo al cliente; el correo genérico no se usará."
	case strings.TrimSpace(p.CorreoGenerico) == "":
		prev.Aviso = "Sin correo genérico, el motor pedirá el correo al cliente."
	case !ValidEmail(p.CorreoGenerico):
		prev.Aviso = "Ese correo genérico no parece válido: mientras tanto el motor pedirá el correo al cliente."
	}
	return prev
}
