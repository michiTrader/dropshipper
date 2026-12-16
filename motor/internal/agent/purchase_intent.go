package agent

import (
	"regexp"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var (
	// Actual purchase intent, not an inquiry, an ad, or a number by itself.
	purchaseCommitment = regexp.MustCompile(`\b(?:quiero (?:comprar|pedir|ordenar|encargar|hacer (?:el|un|mi) pedido|otro pedido|uno|dos|tres|cuatro|cinco|[0-9]+ unidades)|me (?:lo|la|los|las) llevo|me llevo (?:uno|dos|tres|cuatro|cinco|[0-9]+ unidades)|(?:confirmo|acepto) (?:el|mi|la) (?:pedido|compra)|hagamos (?:el|un) pedido|(?:envi[ae]me|mandame|despachame) (?:uno|dos|tres)|(?:aqui estan|te paso|te envio|estos son) mis datos)\b|\b(?:quiero|me llevo|mandame|enviame) una(?: por favor| porfa)?$|^mis datos(?:$| mi correo\b)`)
	purchasePause      = regexp.MustCompile(`\b(?:no (?:quiero|voy a) (?:comprar|pedir)|solo (?:quiero|queria) (?:saber|informacion|preguntar|averiguar)|lo (?:voy a pensar|pienso)|te aviso|por ahora no|no gracias|no estoy interesado|todavia no)\b`)
	purchaseQuestion   = regexp.MustCompile(`\b(?:quieres|deseas|te gustaria) (?:comprar|pedir|encargar|hacer (?:el|un|tu) pedido|realizar (?:el|un|tu) pedido|que te prepare (?:el|tu) pedido)\b|\b(?:te preparo|te hago|hacemos|preparamos|confirmas) (?:el|tu) pedido\b|\bprocedemos con (?:el|tu) pedido\b`)
	shortPurchaseYes   = regexp.MustCompile(`^(?:si|si claro|si por favor|de una|dale|listo|confirmo|correcto|ok|okay|hagale|claro que si)(?: gracias| porfa)?$`)
	personalField      = regexp.MustCompile(`\b(?:datos (?:personales|de envio|del envio|para el envio|de entrega)|correo(?: electronico)?|email|e mail|celular|telefono|nombre completo|nombre y apellido|direccion(?: exacta| completa)?|ubicacion(?: exacta)?|barrio|cedula)\b`)
	locationField      = regexp.MustCompile(`\b(?:ciudad|municipio|departamento|sector|donde estas|donde te encuentras|donde vives)\b`)
	requestField       = regexp.MustCompile(`\b(?:dame|regalame|comparteme|enviame|mandame|pasame|facilitame|indica(?:me)?|proporciona(?:me)?|confirma(?:me)?|necesito|requiero|requerimos|necesitamos|me (?:das|regalas|compartes|envias|mandas|pasas|facilitas|indicas|confirmas|puedes)|puedes (?:darme|enviar|compartir|indicar|confirmar)|cual es|cuales son|te pido|dime|por favor|comparte|envia|completa|rellena|dejanos|escribe)\b`)
	shippingInquiry    = regexp.MustCompile(`\b(?:envio|envian|envias|envian a|entrega|entregan|entregas|demora|tarda|llega|llegan|cobertura|transportadora|contraentrega|contra entrega)\b`)
	paymentMention     = regexp.MustCompile(`\b(?:contra ?entrega|pagas? (?:al recibir|cuando (?:recibas|recibe|llegue|te llegue)|en la entrega)|pago (?:al recibir|anticipado)|anticipo|anticipado|adelanto)\b`)
	codPlain           = regexp.MustCompile(`\b(?:pagas? (?:al recibir|cuando (?:recibas|recibe|llegue|te llegue)|en la entrega)|pago al recibir)\b`)
	advanceMention     = regexp.MustCompile(`\b(?:anticipo|anticipado|adelanto)\b`)
)

func purchaseIntent(history []store.Message, products []catalog.Product) bool {
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate || m.Sender != store.SenderCustomer {
			continue
		}
		text := productWords(customerWrittenText(m.Body) + " " + m.Transcript)
		if purchasePause.MatchString(text) || privacyObjection.MatchString(text) || (dryAfterData.MatchString(text) && privacyHesitation(history[:i+1])) {
			return false
		}
		if purchaseCommitment.MatchString(text) && !strings.Contains(text, "por que") && !strings.Contains(text, "para que") {
			return true
		}
		if p, _ := namedProduct(text, products); p.SKU != "" {
			words := strings.Fields(productWords(p.Name))
			if len(words) > 0 {
				want := regexp.MustCompile(`\b(?:quiero|me llevo|mandame|enviame) (?:un |una |el |la |los |las |dos |tres |[0-9]+ )?` + regexp.QuoteMeta(words[0]) + `s?\b`)
				if want.MatchString(text) {
					return true
				}
			}
		}
		if acceptedPurchaseQuestion(history[:i+1], text) {
			return true
		}
	}
	return false
}

func acceptedPurchaseQuestion(history []store.Message, turn string) bool {
	if !shortPurchaseYes.MatchString(turn) || len(history) < 2 {
		return false
	}
	for i := len(history) - 2; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate {
			continue
		}
		if m.Sender == store.SenderCustomer {
			return false
		}
		if (m.Sender == store.SenderAI || m.Sender == store.SenderOwner) && purchaseQuestion.MatchString(productWords(m.Body)) {
			return true
		}
	}
	return false
}

func prematureDataRequest(reply, turn string) bool {
	// A broad municipality is not personal shipping data, but ask for it only
	// if the customer's own question needs a destination-specific answer.
	for _, part := range strings.Split(reply, "\n") {
		text := productWords(part)
		if personalField.MatchString(text) && (requestField.MatchString(text) || strings.Contains(part, "?") || strings.HasPrefix(text, "nombre completo") || strings.HasPrefix(text, "correo") || strings.HasPrefix(text, "direccion") || strings.HasPrefix(text, "telefono") || strings.HasPrefix(text, "celular") || strings.HasPrefix(text, "barrio")) {
			return true
		}
		if locationField.MatchString(text) && (requestField.MatchString(text) || strings.Contains(part, "?")) && !shippingInquiry.MatchString(productWords(turn)) {
			return true
		}
	}
	return false
}

const codIntroduction = "Manejamos pago contraentrega: pagas al recibir el producto, según la cobertura del destino."

func introduceCOD(reply string, enabled bool) string {
	if !enabled || strings.TrimSpace(reply) == "" {
		return reply
	}
	words := productWords(reply)
	if codPlain.MatchString(words) || advanceMention.MatchString(words) {
		return reply
	}
	if paymentMention.MatchString(words) {
		return strings.TrimSpace(reply) + " En los destinos con cobertura contraentrega, pagas al recibir el producto."
	}
	// Place the reassurance before the closing question, not after it.
	reply = strings.TrimSpace(reply)
	if i := strings.LastIndex(reply, "¿"); i > 0 && strings.HasSuffix(reply, "?") {
		return strings.TrimSpace(reply[:i]) + " " + codIntroduction + " " + reply[i:]
	}
	return reply + " " + codIntroduction
}

func paymentAlreadyExplained(history []store.Message) bool {
	for _, m := range history {
		if m.Direction == store.DirOut && paymentMention.MatchString(productWords(m.Body)) {
			return true
		}
	}
	return false
}
