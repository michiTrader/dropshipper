package agent

import (
	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"testing"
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
