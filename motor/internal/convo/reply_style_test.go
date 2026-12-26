package convo

import (
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestGreetingAfterEarlierConversation(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	const phone = "sim-saludo"
	if _, err := r.st.EnsureContact(t.Context(), phone, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.AddMessage(t.Context(), store.Message{Phone: phone, Direction: store.DirOut, Sender: store.SenderAI,
		Body: "¿Te ayudo con el helicóptero?", CreatedAt: time.Now().Add(-25 * time.Hour), Status: "simulado"}); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.HandleInbound(t.Context(), Inbound{Phone: phone, Text: "buenas tardes", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(t.Context(), phone)
	got := lastOut(t, r.st, phone)
	if len(got) == 0 || got[len(got)-1].Body != "¡Buenas tardes! ¿En qué te puedo ayudar?" {
		t.Fatalf("respuesta: %+v", got)
	}
	if len(r.llm.seen) != 0 {
		t.Fatal("un saludo aislado se puede responder sin llamar al modelo")
	}
}

func TestCatalogReplyCanUseThreeBubbles(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	const phone = "sim-burbujas"
	r.llm.push(text("Con gusto. Tenemos estas opciones: la pizarra y el helicóptero. ¿Te cuento de alguno?"))
	if err := r.eng.HandleInbound(t.Context(), Inbound{Phone: phone, Text: "¿Qué venden?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(t.Context(), phone)
	got := lastOut(t, r.st, phone)
	if len(got) != 3 || got[0].Body != "Con gusto. Tenemos estas opciones:" ||
		got[1].Body != "la pizarra y el helicóptero." || got[2].Body != "¿Te cuento de alguno?" {
		t.Fatalf("respuesta: %+v", got)
	}
}

func TestDirectPriceQuestionGetsOneConciseAnswer(t *testing.T) {
	for _, tc := range []struct{ name, rewrite, want string }{
		{"concise", "Cuesta $89.900.", "Cuesta $89.900."},
		{"protect price", "Cuesta $9.900.", "El precio es de $89.900."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, manualNegocio())
			r.eng.Debounce = time.Hour
			const phone = "sim-estilo"
			r.llm.push(text("El precio es de $89.900. Con todo el gusto del mundo, te puedo contar también cada uno de los detalles del producto y ayudarte a encontrar la opción ideal para ti."), text(tc.rewrite))
			if err := r.eng.HandleInbound(t.Context(), Inbound{Phone: phone, Text: "¿Precio?", Simulated: true}); err != nil {
				t.Fatal(err)
			}
			r.eng.Reply(t.Context(), phone)
			got := lastOut(t, r.st, phone)
			if len(got) == 0 || !strings.HasPrefix(got[0].Body, tc.want) || (tc.name == "concise" && len(got) != 1) {
				t.Fatalf("respuesta: %+v", got)
			}
			if len(r.llm.seen) != 2 || len(r.llm.seen[1].Tools) != 0 || !strings.Contains(r.llm.seen[0].Messages[0].Content, "25 palabras") {
				t.Fatal("el turno corto debe recibir una única edición sin herramientas")
			}
		})
	}
}

func TestPriceAndStockAreSeparateMessages(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	const phone = "sim-precio-stock"
	r.llm.push(text("Sí, el helicóptero volador inteligente: 3 unidades quedan en *$242.700*, $80.900 cada una. El stock sigue pendiente de confirmar, no puedo prometerte el despacho aún."))
	if err := r.eng.HandleInbound(t.Context(), Inbound{Phone: phone, Text: "¿Me confirmas la cotización anterior del helicóptero?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(t.Context(), phone)
	got := lastOut(t, r.st, phone)
	if len(got) != 3 || !strings.Contains(got[0].Body, "$242.700") ||
		!strings.Contains(got[0].Body, "$80.900") || !strings.HasPrefix(got[1].Body, "El stock") ||
		!strings.Contains(got[2].Body, "pago contraentrega") {
		t.Fatalf("respuesta: %+v", got)
	}
}
