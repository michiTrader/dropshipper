package agent

import (
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestQuoteContextReachesTheModelWithoutChangingCustomerIntent(t *testing.T) {
	history := []store.Message{{
		Phone: "573001112233", Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "aqui",
		QuotedID: "wamid.SUMMARY", QuotedFrom: store.QuoteFromBusiness,
		QuotedText: "Resumen de tu pedido\nDirección: calle 55 # 44 33, Medellín, Antioquia",
	}}
	// Heuristics (intent, product, purchase) must keep reading only what the
	// customer wrote; the quoted summary is context for the model.
	if got := strings.TrimSpace(customerTurnText(history)); got != "aqui" {
		t.Fatalf("el texto citado no debe alterar el mensaje del cliente: %q", got)
	}
	msgs := toLLMHistory(history)
	if len(msgs) != 1 || msgs[0].Role != "user" {
		t.Fatalf("historial: %+v", msgs)
	}
	for _, want := range []string{"El cliente respondió a uno de tus mensajes anteriores", "Medellín", "aqui"} {
		if !strings.Contains(msgs[0].Content, want) {
			t.Fatalf("falta %q en el contexto:\n%s", want, msgs[0].Content)
		}
	}
	own := []store.Message{{
		Phone: "x", Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "esa",
		QuotedFrom: store.QuoteFromCustomer, QuotedText: "quiero el azul",
	}}
	if got := toLLMHistory(own); len(got) != 1 || !strings.Contains(got[0].Content, "un mensaje anterior del cliente") || !strings.Contains(got[0].Content, "quiero el azul") {
		t.Fatalf("cita propia: %+v", got)
	}
	unknown := []store.Message{{
		Phone: "x", Direction: store.DirIn, Sender: store.SenderCustomer, Kind: "text", Body: "si", QuotedID: "wamid.OLD",
	}}
	if got := toLLMHistory(unknown); len(got) != 1 || !strings.Contains(got[0].Content, "respondió a un mensaje anterior") {
		t.Fatalf("cita sin texto: %+v", got)
	}
}
