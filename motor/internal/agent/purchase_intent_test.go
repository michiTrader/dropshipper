package agent

import (
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestPurchaseIntentDistinguishesInterestFromAcceptance(t *testing.T) {
	products := []catalog.Product{{SKU: "HELI", Name: "Helicóptero inteligente"}}
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"Hola, quiero información del helicóptero", false},
		{"Me interesa el helicóptero", false},
		{"Quiero una foto", false},
		{"¿Por qué piden mis datos?", false},
		{"Cuánto cuesta?", false},
		{"No quiero comprar todavía", false},
		{"Quiero un helicóptero", true},
		{"Me lo llevo", true},
		{"Quiero comprar dos", true},
		{"Sí", false},
	} {
		if got := purchaseIntent([]store.Message{{Sender: store.SenderCustomer, Body: tc.body}}, products); got != tc.want {
			t.Errorf("%q: %v, want %v", tc.body, got, tc.want)
		}
	}
	for _, tc := range []struct {
		question string
		want     bool
	}{{"¿Quieres hacer el pedido?", true}, {"¿Quieres ver el video?", false}} {
		if got := purchaseIntent([]store.Message{{Sender: store.SenderAI, Body: tc.question}, {Sender: store.SenderCustomer, Body: "Sí, por favor"}}, products); got != tc.want {
			t.Errorf("%q: %v, want %v", tc.question, got, tc.want)
		}
	}
}

// The customer accepts in their own words and the AI asks for confirmation in
// its own words. Every pair here must count as an accepted purchase, otherwise
// the engine blocks the order tools and the AI asks again forever.
func TestPurchaseIntentRecognizesNaturalAcceptance(t *testing.T) {
	products := []catalog.Product{{SKU: "HELI", Name: "Helicóptero volador inteligente"}}
	questions := []string{
		"¿Confirmas que quieres hacer el pedido?",
		"¿Quieres que hagamos el pedido?",
		"¿Me confirmas con un «sí» para gestionar el pedido?",
		"¿Confirmas que sí lo pedimos?",
		"¿Lo confirmas?",
	}
	answers := []string{
		"sí quiero", "que sí ome", "ya le había dicho que sí", "que siii",
		"pero ya te dije que síiii", "dale", "sí, claro", "sí, pero ¿cuánto demora el envío?",
	}
	for _, q := range questions {
		for _, a := range answers {
			history := []store.Message{{Sender: store.SenderAI, Body: q}, {Sender: store.SenderCustomer, Body: a}}
			if !purchaseIntent(history, products) {
				t.Errorf("%q + %q: no se reconoció la aceptación", q, a)
			}
		}
	}
}

func TestPurchaseIntentKeepsQuestionsAndMediaAsksOut(t *testing.T) {
	products := []catalog.Product{{SKU: "HELI", Name: "Helicóptero volador inteligente"}}
	for _, body := range []string{
		"envíame una foto",
		"quiero una foto del helicóptero",
		"mándame el video",
		"quiero información",
		"no quiero comprar todavía",
		"solo quiero saber el precio",
		"sí, pero primero quiero saber el precio",
	} {
		history := []store.Message{{Sender: store.SenderAI, Body: "¿Te gustaría hacer el pedido?"}, {Sender: store.SenderCustomer, Body: body}}
		if purchaseIntent(history, products) {
			t.Errorf("%q: se tomó como aceptación", body)
		}
	}
	if purchaseIntent([]store.Message{{Sender: store.SenderCustomer, Body: "sí"}}, products) {
		t.Error("un «sí» sin pregunta previa no es aceptación")
	}
}

func TestOrderQuantityIsAnOrder(t *testing.T) {
	products := []catalog.Product{{SKU: "HELI", Name: "Helicóptero volador inteligente"}}
	for _, body := range []string{"bien envíeme 1 heli", "quiero 2", "mándame uno"} {
		if !purchaseIntent([]store.Message{{Sender: store.SenderCustomer, Body: body}}, products) {
			t.Errorf("%q: es un pedido", body)
		}
	}
}

// The exact exchange reported from WhatsApp: the customer orders with
// "mándeme…" and answers the AI's "¿Me confirmas que quieres…?" with
// "te confirmo sí". Every one of those must count as acceptance.
func TestPurchaseIntentAcceptsPoliteOrdersAndTypoConfirmations(t *testing.T) {
	products := []catalog.Product{{SKU: "HELI", Name: "Helicóptero volador inteligente"}}
	for _, body := range []string{"mandeme un helicopero", "mándeme un helicóptero", "mandenme uno"} {
		if !purchaseIntent([]store.Message{{Sender: store.SenderCustomer, Body: body}}, products) {
			t.Errorf("%q: es un pedido", body)
		}
	}
	history := []store.Message{
		{Sender: store.SenderCustomer, Body: "¿Cuánto vale?"},
		{Sender: store.SenderAI, Body: "Con gusto. ¿Me confirmas que quieres 1 helicóptero volador inteligente por $59.900?"},
		{Sender: store.SenderCustomer, Body: "te confirmo si"},
	}
	if !purchaseIntent(history, products) {
		t.Error("«te confirmo si» tras la pregunta del agente debía contar como aceptación")
	}
	data := []store.Message{
		{Sender: store.SenderCustomer, Body: "quiero"},
		{Sender: store.SenderAI, Body: "¿Me confirmas la dirección del pedido?"},
		{Sender: store.SenderCustomer, Body: "sí"},
	}
	if acceptedPurchaseQuestion(data, productWords("sí")) {
		t.Error("una pregunta por la dirección no es pregunta de compra")
	}
}

// The engine only blocks messages that are evidently not a purchase. Any
// clear acceptance in the customer's own words is left to the model.
func TestClearlyNotBuyingOnlyBlocksEvidentQuestionsAndRefusals(t *testing.T) {
	products := []catalog.Product{{SKU: "HELI", Name: "Helicóptero volador inteligente"}}
	blocked := []string{
		"¿Cuánto vale?", "¿Qué precio tiene?", "Hola, info de las gomitas", "quiero información",
		"mándame una foto", "no quiero comprar todavía", "mejor no", "hola", "gracias", "¿Cuánto demora el envío?",
	}
	for _, body := range blocked {
		if !clearlyNotBuying([]store.Message{{Direction: store.DirIn, Sender: store.SenderCustomer, Body: body}}, products) {
			t.Errorf("%q: debía quedar bloqueado", body)
		}
	}
	allowed := []string{"listo, mándelo pues", "dele el azul porfa", "me lo envía por favor", "te confirmo si", "si, hágale", "quiero dos"}
	for _, body := range allowed {
		if clearlyNotBuying([]store.Message{{Direction: store.DirIn, Sender: store.SenderCustomer, Body: body}}, products) {
			t.Errorf("%q: no debía bloquearse; decide la IA", body)
		}
	}
}

func TestPrematureDataRequestAllowsOnlyNecessaryMunicipality(t *testing.T) {
	if !prematureDataRequest("¿Me compartes tu correo y teléfono?", "cuanto vale") {
		t.Fatal("no detecta datos personales")
	}
	if !prematureDataRequest("¿En qué municipio estás?", "precio") {
		t.Fatal("pide ubicación sin necesidad")
	}
	// A direct shipping question can need a broad destination, not an address.
	if prematureDataRequest("¿En qué municipio estás?", "cuanto demora el envio") {
		t.Fatal("bloquea consulta de cobertura legítima")
	}
	if !prematureDataRequest("¿Me envías tu dirección exacta?", "cuanto demora el envio") {
		t.Fatal("dirección exacta prematura")
	}
}
