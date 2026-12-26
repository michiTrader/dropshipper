package convo

import (
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// A WhatsApp reply quotes the order summary; the AI must receive that text as
// context so "aqui" is understood as the address/city in the summary.
func TestWhatsAppReplyPassesTheQuotedMessageToTheAI(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = 15 * time.Millisecond
	ctx := t.Context()
	const phone = "sim-cita"
	if _, err := r.st.EnsureContact(ctx, phone, "", true); err != nil {
		t.Fatal(err)
	}
	summary := "📦 Resumen de tu pedido\n• Dirección: calle 55 # 44 33 apt 222, Medellín, Antioquia"
	if _, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirOut, Sender: store.SenderAI,
		Body: summary, WAID: "wamid.summary", Status: "enviado"}); err != nil {
		t.Fatal(err)
	}
	r.llm.push(text("Si estás en Medellín, el pago es contraentrega."))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "wamid.reply", Text: "aqui",
		QuotedWAID: "wamid.summary", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r, phone, 1)
	out := lastOut(t, r.st, phone)
	if len(out) != 1 || !strings.Contains(out[0].Body, "contraentrega") {
		t.Fatalf("respuesta: %+v", out)
	}
	ms, _ := r.st.Messages(ctx, phone, 0, 0)
	var replyMsg store.Message
	for _, m := range ms {
		if m.WAID == "wamid.reply" {
			replyMsg = m
		}
	}
	if replyMsg.QuotedID != "wamid.summary" || replyMsg.QuotedFrom != store.QuoteFromBusiness || !strings.Contains(replyMsg.QuotedText, "Medellín") {
		t.Fatalf("cita guardada: %+v", replyMsg)
	}
	joined := ""
	for _, m := range r.llm.seen[0].Messages {
		joined += m.Content + "\n"
	}
	for _, want := range []string{"uno de tus mensajes anteriores", "Resumen de tu pedido", "Medellín", "aqui"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("falta %q en el prompt:\n%s", want, joined)
		}
	}
}

func TestWhatsAppReplyFallsBackToThePreviewText(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = 15 * time.Millisecond
	ctx := t.Context()
	const phone = "sim-cita-2"
	r.llm.push(text("Perfecto, gracias."))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "wamid.reply2", Text: "ese",
		QuotedWAID: "wamid.otro", QuotedText: "¿Te lo envío a tu casa?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r, phone, 1)
	joined := ""
	for _, m := range r.llm.seen[0].Messages {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "¿Te lo envío a tu casa?") || !strings.Contains(joined, "ese") {
		t.Fatalf("no llegó el texto citado al prompt:\n%s", joined)
	}
	ms, _ := r.st.Messages(ctx, phone, 0, 0)
	var replyMsg store.Message
	for _, m := range ms {
		if m.WAID == "wamid.reply2" {
			replyMsg = m
		}
	}
	if replyMsg.QuotedText != "¿Te lo envío a tu casa?" || replyMsg.QuotedFrom != "" {
		t.Fatalf("cita desde el canal: %+v", replyMsg)
	}
}
