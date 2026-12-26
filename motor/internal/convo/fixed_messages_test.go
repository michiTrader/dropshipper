package convo

import (
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
)

func TestCustomFixedProductQuestion(t *testing.T) {
	n := manualNegocio()
	n.Mensajes.PreguntaProducto = "¡Hola! ¿Cuál de nuestros productos te interesa?"
	r := newRig(t, n)
	r.eng.Debounce = time.Hour
	ctx := t.Context()
	if _, err := r.sv.Catalog.Save(ctx, catalog.Product{SKU: "PIZARRA", Name: "Pizarra LED", Active: true,
		Offers: []catalog.Offer{{ID: "1x", Units: 1, Price: 89900}}}); err != nil {
		t.Fatal(err)
	}
	const phone = "sim-fija-producto"
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "precio", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	out := lastOut(t, r.st, phone)
	if len(out) != 1 || out[0].Body != "¡Hola! ¿Cuál de nuestros productos te interesa?" {
		t.Fatalf("respuesta fija propia: %+v", out)
	}
	if len(r.llm.seen) != 0 {
		t.Fatal("la pregunta fija por producto no debe consultar al modelo")
	}
}

func TestCustomFixedSocialReplies(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"saludo", "hola", "¡Hola! Dime, ¿en qué te ayudo?"},
		{"como estas", "hola, ¿cómo estás?", "¡Hola! Muy bien, gracias. ¿Y tú?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := manualNegocio()
			n.Mensajes.Ayuda = "Dime, ¿en qué te ayudo?"
			n.Mensajes.ComoEstas = "Muy bien, gracias. ¿Y tú?"
			r := newRig(t, n)
			r.eng.Debounce = time.Hour
			ctx := t.Context()
			const phone = "sim-fija-social"
			if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: tc.text, Simulated: true}); err != nil {
				t.Fatal(err)
			}
			r.eng.Reply(ctx, phone)
			out := lastOut(t, r.st, phone)
			if len(out) != 1 || out[0].Body != tc.want {
				t.Fatalf("respuesta fija social: %+v", out)
			}
			if len(r.llm.seen) != 0 {
				t.Fatal("las respuestas sociales fijas no deben consultar al modelo")
			}
		})
	}
}
