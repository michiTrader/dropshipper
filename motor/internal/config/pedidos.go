package config

import "strings"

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
