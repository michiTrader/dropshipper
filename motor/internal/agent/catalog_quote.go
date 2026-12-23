package agent

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var (
	priceQuestion = regexp.MustCompile(`\b(?:cuanto(?:s|a|as)? (?:por|vale[n]?|cuesta[n]?|cobr[a-z]*|deja[n]?|sale[n]?|seria[n]?|queda[n]?|es|la|lo|las|los)|precio|cotiza[a-z]*|ofertas?|descuentos?|promocion(?:es)?|rebajas?|cada un[ao])\b`)
	orderQuantity = regexp.MustCompile(`(?:^|\b(?:por|para|de|comprar|pedir|necesito|quiero|serian|llevo|dame|vale[n]?|cuesta[n]?|quedan) )(?:las? |los? )?(` + quantityWords + `)(?: |$)`)
	unitQuantity  = regexp.MustCompile(`\b(` + quantityWords + `) (?:unidades|piezas|cajas|frascos|pizarras|tableros)\b`)
	// Remove monetary amounts BEFORE normalizing punctuation: $109.900 would
	// otherwise become two separate numbers (109 and 900).
	quantityMoney = regexp.MustCompile(`(?i)\$\s*\d[\d.,]*|\b\d+(?:[.,]\d+)+\b|\b\d+(?:\s+\d{3})*\s*(?:mil(?:es)?|pesos|cop)\b|\b\d{1,3}(?:[ \t]+\d{3})+\b`)
)

func requestedQuantity(text string) int {
	text = productWords(quantityMoney.ReplaceAllString(customerWrittenText(text), " importe "))
	if strings.Contains(text, "cada una") || strings.Contains(text, "cada uno") {
		text = strings.NewReplacer("cada una", "", "cada uno", "").Replace(text)
	}
	match := orderQuantity.FindStringSubmatch(text)
	if match == nil {
		match = unitQuantity.FindStringSubmatch(text)
	}
	if match == nil {
		return 0
	}
	if n, err := strconv.Atoi(match[1]); err == nil {
		return n
	}
	for i, word := range strings.Fields("un dos tres cuatro cinco seis siete ocho nueve diez once doce trece catorce quince") {
		if match[1] == word {
			return i + 1
		}
	}
	switch match[1] {
	case "uno", "una":
		return 1
	case "veinte":
		return 20
	}
	return 0
}

// catalogQuote answers direct price and discount questions from the current
// catalog, without copying an earlier quote or substituting a different combo.
func (s *Seller) catalogQuote(ctx context.Context, phone string, history []store.Message, product catalog.Product, products []catalog.Product) string {
	if len(history) == 0 || history[len(history)-1].Direction != store.DirIn {
		return ""
	}
	rawTurn := customerTurnText(history)
	turn := productWords(rawTurn)
	units := requestedQuantity(rawTurn)
	if !priceQuestion.MatchString(turn) {
		// The customer might only name the product after we asked which one.
		if product.SKU == "" || !s.answeredProductQuestion(history, product, products) {
			return ""
		}
	}
	if product.SKU == "" {
		if len(products) > 1 && genericProductRequest.MatchString(turn) {
			return s.neg().Mensajes.PreguntaProductoTexto()
		}
		return ""
	}
	if units == 0 {
		for i := len(history) - 1; i >= 0; i-- {
			m := history[i]
			if m.Sender != store.SenderCustomer || m.Status == store.MsgLate {
				continue
			}
			body := customerWrittenText(m.Body) + " " + m.Transcript
			if previous, named := namedProduct(body, products); (named && previous.SKU != product.SKU) || (m.AdSKU != "" && m.AdSKU != product.SKU) {
				break
			}
			if units = requestedQuantity(body); units > 0 {
				break
			}
		}
	}
	if units == 0 {
		return ""
	}
	var orderID int64
	if order, err := s.Store.OpenOrderFor(ctx, phone); err == nil && order.ProductSKU == product.SKU && order.Status == store.OrderDraft {
		orderID = order.ID
	}
	total, stockErr, err := s.Sales.QuoteForChat(ctx, phone, product.SKU, units, orderID)
	if err != nil {
		return ""
	}
	if units == 1 {
		return fmt.Sprintf("Una unidad de %s cuesta $%s.", product.Name, catalog.FormatCOP(total))
	}
	var unit string
	if total%int64(units) == 0 {
		unit = fmt.Sprintf(" ($%s cada una)", catalog.FormatCOP(total/int64(units)))
	}
	quote := fmt.Sprintf("Por %d unidades de %s: $%s en total%s.", units, product.Name, catalog.FormatCOP(total), unit)
	if stockErr != nil && strings.Contains(turn, "stock") {
		quote += "\n\nLa disponibilidad está por confirmar."
	}
	return quote
}

func (s *Seller) answeredProductQuestion(history []store.Message, product catalog.Product, products []catalog.Product) bool {
	if selected, _ := namedProduct(customerTurnText(history), products); selected.SKU != product.SKU {
		return false
	}
	// Accept the configured question and the default one (texts already in the
	// chat history before the owner edited the message), with or without a
	// greeting prefix added by sellerMessage.
	fixed := s.neg().Mensajes.PreguntaProductoTexto()
	for i := len(history) - 2; i >= 0; i-- {
		m := history[i]
		if m.Direction == store.DirOut {
			return strings.Contains(m.Body, fixed) || strings.Contains(m.Body, config.DefaultPreguntaProducto)
		}
	}
	return false
}
