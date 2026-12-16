package agent

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// ConversationProduct exposes the same resolution used by the seller to the
// owner panel. It reads saved context only and never invokes the AI.
func (s *Seller) ConversationProduct(ctx context.Context, phone string) (catalog.Product, error) {
	history, err := s.Store.RecentMessages(ctx, phone, s.neg().Conversacion.HistorialMaximo)
	if err != nil {
		return catalog.Product{}, err
	}
	delivered := history[:0]
	for _, m := range history {
		if m.Direction == store.DirOut {
			switch m.Status {
			case "pendiente_envio", "sin_whatsapp", "fallido", "failed":
				continue
			}
		}
		delivered = append(delivered, m)
	}
	p, _ := productContext(delivered, s.activeProducts())
	return p, nil
}

const askProduct = "¿Qué producto estás buscando?"
const genericHello = `(?:hola|buenas(?: tardes| noches)?|buenos dias|buen dia)`
const quantityWords = `(?:[0-9]+|un|uno|una|dos|tres|cuatro|cinco|seis|siete|ocho|nueve|diez|once|doce|trece|catorce|quince|veinte)`

var genericProductRequest = regexp.MustCompile(`^(?:` + genericHello + `$|(?:` + genericHello + ` )?` +
	`(?:(?:(?:quiero(?: comprar| pedir)?|necesito|busco|dame|me interesan?|me das|me vende|me puede vender|tiene[n]?|mandame|env[ií]ame|serian) )?` + quantityWords +
	`(?: (?:unidades?|productos?|piezas?|frascos?|cajas?))?|(?:cuanto(?: cuesta[n]?| vale[n]?| sale[n]?| seria)?|precio|valor|cotizacion)(?: (?:por |para |de )?` + quantityWords +
	`(?: unidades?)?)?|(?:quiero|necesito|busco)(?: comprar| pedir)?|(?:quiero |necesito |dame )?(?:mas )?informacion|me das informacion)(?: por favor| gracias| porfa)?$)`)

var productAccents = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u")

func productWords(text string) string {
	text = productAccents.Replace(strings.ToLower(text))
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// WhatsApp Cloud and Web append the ad metadata to the stored message. Keep
// it for identifying the product, never for interpreting customer intent.
func customerWrittenText(body string) string {
	if i := strings.Index(body, "[Llegó desde el anuncio:"); i >= 0 {
		return strings.TrimSpace(body[:i])
	}
	return body
}

func namedProduct(text string, products []catalog.Product) (catalog.Product, bool) {
	text = " " + productWords(text) + " "
	var match catalog.Product
	for _, p := range products {
		name, sku := productWords(p.Name), productWords(p.SKU)
		if name == "" || !(strings.Contains(text, " "+name+" ") || (sku != "" && strings.Contains(text, " "+sku+" "))) {
			continue
		}
		if match.SKU != "" {
			return catalog.Product{}, true
		}
		match = p
	}
	if match.SKU == "" {
		// Accept a distinctive first word such as “pizarra” or “pizarras”
		// when it identifies exactly one product in the active catalog.
		for _, p := range products {
			words := strings.Fields(productWords(p.Name))
			if len(words) == 0 || len(words[0]) < 5 {
				continue
			}
			word := words[0]
			if strings.Contains(text, " "+word+" ") || strings.Contains(text, " "+word+"s ") {
				if match.SKU != "" {
					return catalog.Product{}, true
				}
				match = p
			}
		}
	}
	return match, match.SKU != ""
}

func customerTurnText(history []store.Message) string {
	var current []string
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate {
			continue
		}
		if m.Direction != store.DirIn {
			break
		}
		current = append(current, customerWrittenText(m.Body)+" "+m.Transcript)
	}
	for left, right := 0, len(current)-1; left < right; left, right = left+1, right-1 {
		current[left], current[right] = current[right], current[left]
	}
	return strings.Join(current, " ")
}

// productContext uses only customer or operator messages and trusted ad metadata.
// A product guessed by an earlier automatic reply is not a selection.
func productContext(history []store.Message, products []catalog.Product) (catalog.Product, bool) {
	generic := genericProductRequest.MatchString(productWords(customerTurnText(history)))
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Status == store.MsgLate || (m.Sender != store.SenderCustomer && m.Sender != store.SenderOwner) {
			continue
		}
		if p, found := namedProduct(customerWrittenText(m.Body)+" "+m.Transcript, products); found {
			return p, generic
		}
		for _, p := range products {
			if m.AdSKU == p.SKU {
				return p, generic
			}
		}
		if p, found := namedProduct(m.Body+" "+m.Transcript, products); found {
			return p, generic
		}
	}
	return catalog.Product{}, generic
}
