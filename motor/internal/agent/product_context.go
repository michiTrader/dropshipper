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

// genericNameWords are words that don't identify a product by themselves:
// connectors, ordinary adjectives and words present in almost any chat. They
// are skipped when a product name is matched word by word or by a short form.
var genericNameWords = map[string]bool{
	"al": true, "algo": true, "ahora": true, "antes": true, "aqui": true,
	"bien": true, "buena": true, "buenas": true, "bueno": true, "buenos": true, "busca": true, "busco": true,
	"cada": true, "casa": true, "ciudad": true, "color": true, "colores": true, "como": true,
	"compra": true, "comprar": true, "con": true, "control": true, "correo": true, "cosa": true, "cosas": true,
	"cual": true, "cuales": true, "cuando": true, "cuanta": true, "cuantas": true, "cuanto": true, "cuantos": true,
	"cuesta": true, "cuestan": true, "de": true, "decir": true, "del": true, "departamento": true, "desde": true,
	"despues": true, "detalle": true, "detalles": true, "dia": true, "dias": true, "dime": true,
	"direccion": true, "donde": true, "el": true, "en": true, "entre": true, "envian": true, "envio": true,
	"es": true, "esa": true, "ese": true, "eso": true, "esta": true, "estas": true, "este": true, "esto": true,
	"estos": true, "gracias": true, "hace": true, "hacen": true, "hacer": true, "hago": true, "hasta": true,
	"hola": true, "info": true, "informacion": true, "inalambrica": true, "inalambrico": true, "inteligente": true,
	"kit": true, "la": true, "las": true, "le": true, "lo": true, "los": true, "luego": true,
	"maneja": true, "manejan": true, "marca": true, "mas": true, "medidas": true, "menos": true,
	"mira": true, "mire": true, "modelo": true, "mucha": true, "muchas": true, "mucho": true, "muchos": true,
	"muy": true, "nada": true, "necesito": true, "necesitamos": true, "negro": true, "negra": true, "noche": true,
	"noches": true, "nombre": true, "nuevo": true, "nueva": true, "nunca": true, "o": true, "oiga": true,
	"original": true, "otra": true, "otras": true, "otro": true, "otros": true, "oye": true, "pago": true,
	"pagar": true, "para": true, "pedido": true, "pedidos": true, "pero": true, "poco": true, "poca": true,
	"poder": true, "podria": true, "podrias": true, "por": true, "porque": true, "portatil": true, "precio": true,
	"premium": true, "profesional": true, "puede": true, "pueden": true, "puedes": true, "puedo": true,
	"que": true, "queda": true, "quedan": true, "quien": true, "quienes": true, "quiero": true, "quiere": true,
	"quieren": true, "quisiera": true, "recargable": true, "remota": true, "remoto": true, "rojo": true, "roja": true,
	"saber": true, "sale": true, "salen": true, "se": true, "segun": true, "señor": true, "señora": true,
	"seria": true, "serian": true, "siempre": true, "sin": true, "sobre": true, "solo": true, "su": true, "sus": true,
	"tambien": true, "tanto": true, "telefono": true, "tener": true, "tengo": true, "tiene": true, "tienen": true,
	"tienes": true, "todo": true, "todos": true, "toda": true, "todas": true, "vale": true, "vende": true,
	"venden": true, "vendes": true, "venir": true, "verde": true, "volador": true, "voladora": true, "y": true,
	"ya": true, "yo": true,
}

// productAbbreviation reports whether tok is a natural short form of word,
// such as heli for helicoptero or bici for bicicleta. It needs a distinctive
// prefix and rejects common words, so para or esta never pick a product.
func productAbbreviation(tok, word string) bool {
	t, w := []rune(tok), []rune(word)
	if len(t) < 4 || len(t) >= len(w) || len(w)-len(t) < 3 || genericNameWords[tok] {
		return false
	}
	return strings.HasPrefix(word, tok)
}

func containsToken(tokens []string, want string) bool {
	for _, tok := range tokens {
		if tok == want {
			return true
		}
	}
	return false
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
	if match.SKU != "" {
		return match, true
	}
	// Accept a distinctive word of the name (for example pizarra, helicóptero)
	// or its natural short form (heli, bici) when it identifies exactly one
	// product in the active catalog.
	tokens := strings.Fields(text)
	for _, p := range products {
		identified := false
		for _, word := range strings.Fields(productWords(p.Name)) {
			if len([]rune(word)) < 4 || genericNameWords[word] {
				continue
			}
			if containsToken(tokens, word) || containsToken(tokens, word+"s") || containsToken(tokens, word+"es") {
				identified = true
				break
			}
			for _, tok := range tokens {
				if productAbbreviation(tok, word) {
					identified = true
					break
				}
			}
			if identified {
				break
			}
		}
		if !identified {
			continue
		}
		if match.SKU != "" {
			return catalog.Product{}, true
		}
		match = p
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
