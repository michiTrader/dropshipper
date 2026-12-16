package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var priceObjection = regexp.MustCompile(`\b(?:car[oa]s?|costos[oa]s?|muy alto|mucho dinero|se sale de mi presupuesto|mas barat[oa]|(?:me|nos) (?:lo |la )?(?:rebajas?|bajas?|descuentas?)|(?:me haces|alguna|un|una) (?:rebaja|descuento)|mejor precio|precio minimo|ultimo precio|cuanto me lo dejas)\b`)
var privacyObjection = regexp.MustCompile(`\b(?:estafa\w*|robar\w*|ladron\w*|desconf\w*|no confio|no me da confianza|no (?:doy|paso|comparto|envio|quiero dar|quiero compartir|voy a dar)\b.{0,40}\b(?:datos|informacion|correo|telefono|celular|direccion|ubicacion)|(?:para que|por que)\b.{0,40}\b(?:datos|informacion|correo|telefono|celular|direccion|ubicacion))\b`)
var dryAfterData = regexp.MustCompile(`^(?:no|no gracias|ok|okay|bueno|listo|gracias|mmm+|mm+|ah|aj[aá]|no se|esta bien|entiendo|te aviso|yo te aviso|no doy eso|no la doy|no lo doy|no los doy|no la paso|no los paso)$`)

func freeShipping(p catalog.Product) bool {
	// The store has requested complimentary shipping; an explicitly configured
	// contrary product shipping condition takes priority.
	words := productWords(p.Shipping.Cost)
	return words == "" || strings.Contains(words, "gratis") || strings.Contains(words, "sin costo") || strings.Contains(words, "incluido")
}

func paymentAndShipping(p catalog.Product) string {
	if freeShipping(p) {
		return "El envío es gratis y manejamos pago contraentrega: pagas al recibir el producto, según cobertura del destino."
	}
	return codIntroduction
}

func privacyHesitation(history []store.Message) bool {
	turn := productWords(customerTurnText(history))
	if privacyObjection.MatchString(turn) {
		return true
	}
	if !dryAfterData.MatchString(turn) {
		return false
	}
	seenOutbound := false
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate {
			continue
		}
		if m.Direction == store.DirIn {
			if seenOutbound {
				break
			}
			continue
		}
		seenOutbound = true
		if (m.Sender == store.SenderAI || m.Sender == store.SenderOwner) && prematureDataRequest(m.Body, "") {
			return true
		}
	}
	return false
}

func trustRecovery(p catalog.Product) string {
	return "Te entiendo, disculpa si te pedimos información antes de tiempo. No necesitas compartir tus datos para consultar." + "\n\n" + paymentAndShipping(p) + "\n\nSi decides pedirlo, tú eliges la dirección donde puedas recibirlo; no tiene que ser tu casa. Los datos del envío solo se solicitan cuando quieras confirmar la compra."
}

func concessionQuantity(history []store.Message, p catalog.Product, products []catalog.Product) int {
	if n := requestedQuantity(customerTurnText(history)); n > 0 {
		return n
	}
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate || m.Sender != store.SenderCustomer {
			continue
		}
		body := customerWrittenText(m.Body) + " " + m.Transcript
		if previous, named := namedProduct(body, products); named && previous.SKU != p.SKU {
			break
		}
		if m.AdSKU != "" && m.AdSKU != p.SKU {
			break
		}
		if n := requestedQuantity(body); n > 0 {
			return n
		}
	}
	return 1
}

func (s *Seller) priceConcession(ctx context.Context, phone string, history []store.Message, p catalog.Product, products []catalog.Product) string {
	turn := productWords(customerTurnText(history))
	if !priceObjection.MatchString(turn) || strings.Contains(turn, "no esta caro") || strings.Contains(turn, "no es caro") {
		return ""
	}
	if p.SKU == "" {
		return "Con gusto te ayudo con el precio. ¿Qué producto te interesa?"
	}
	units := concessionQuantity(history, p, products)
	d, err := s.Sales.GrantConcession(ctx, phone, p.SKU, units)
	if err != nil {
		return "Te entiendo. Por ahora ese es el mejor precio que podemos ofrecerte. " + paymentAndShipping(p)
	}
	if d.SKU != p.SKU || d.Units != units {
		return "Entiendo. La rebaja de $5.000 solo se aplica una vez a la opción que ya te cotizamos, no se acumula con otras cantidades."
	}
	qty := ""
	if units > 1 {
		qty = fmt.Sprintf(" las %d unidades", units)
	}
	return fmt.Sprintf("Te entiendo. Puedo dejarte%s en $%s, con una rebaja única de $5.000. Ese es el precio final.\n\n%s\n\n¿Te gustaría hacer el pedido?", qty, catalog.FormatCOP(d.Total), paymentAndShipping(p))
}
