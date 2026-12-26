package convo

import (
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
)

func TestSellerAsksForProductBeforeGuessing(t *testing.T) {
	for _, scenario := range []struct {
		name, text, adSKU, priorAnswer, want string
	}{
		{name: "quantity only", text: "Hola, necesito tres", want: "¿Qué producto estás buscando?"},
		{name: "price only", text: "¿Cuánto por 2?", want: "¿Qué producto estás buscando?"},
		{name: "previous guess", text: "Quiero tres", priorAnswer: "Vendemos frascos de LullaBites", want: "¿Qué producto estás buscando?"},
		{name: "ad identifies product", text: "Hola, necesito tres", adSKU: "PIZARRA", want: "Texto generado"},
		{name: "customer names product", text: "Hola, necesito tres pizarras", want: "Texto generado"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			r := newRig(t, manualNegocio())
			ctx := t.Context()
			r.eng.Debounce = time.Hour
			_, err := r.sv.Catalog.Save(ctx, catalog.Product{SKU: "PIZARRA", Name: "Pizarra LED", Active: true,
				Offers: []catalog.Offer{{ID: "1x", Units: 1, Price: 89900}}})
			if err != nil {
				t.Fatal(err)
			}
			const phone = "sim-producto"
			if scenario.priorAnswer != "" {
				r.llm.push(text(scenario.priorAnswer))
				if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "Vengo del anuncio", Simulated: true}); err != nil {
					t.Fatal(err)
				}
				r.eng.Reply(ctx, phone)
			}
			previousCalls := len(r.llm.seen)
			r.llm.push(text("Texto generado"))
			if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: scenario.text, AdSKU: scenario.adSKU, Simulated: true}); err != nil {
				t.Fatal(err)
			}
			r.eng.Reply(ctx, phone)
			out := lastOut(t, r.st, phone)
			if len(out) != 1 || !strings.Contains(out[0].Body, scenario.want) {
				t.Fatalf("respuesta: %+v", out)
			}
			if scenario.want == "Texto generado" {
				calls := r.llm.seen[previousCalls:]
				if len(calls) != 1 || !strings.Contains(calls[0].Messages[0].Content, "El producto identificado en este hilo es Pizarra LED") {
					t.Fatal("faltó el producto identificado en el contexto de Sofía")
				}
			} else if len(r.llm.seen) != previousCalls {
				t.Fatal("se consultó al modelo antes de aclarar el producto")
			}
		})
	}
}

// Two quick messages, precio and the short name heli, must quote the
// helicopter instead of asking which product the customer means.
func TestPriceThenHeliUsesTheHelicopter(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = 50 * time.Millisecond
	r.eng.BubblePause = -1
	ctx := t.Context()
	if _, err := r.sv.Catalog.Save(ctx, catalog.Product{SKU: "HELI", Name: "Helicóptero a control remoto", Active: true,
		Offers: []catalog.Offer{{ID: "1x", Units: 1, Price: 89900}}}); err != nil {
		t.Fatal(err)
	}
	const phone = "sim-heli"
	r.llm.push(text("El Helicóptero a control remoto cuesta $89.900."))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "h1", Text: "precio", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "h2", Text: "heli", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r, phone, 1)
	out := lastOut(t, r.st, phone)
	if len(out) != 1 || !strings.Contains(out[0].Body, "89.900") {
		t.Fatalf("respuesta: %+v", out)
	}
	if len(r.llm.seen) != 1 {
		t.Fatalf("debía responder la IA con el producto identificado, llamadas: %d", len(r.llm.seen))
	}
	joined := ""
	for _, m := range r.llm.seen[0].Messages {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "producto identificado en este hilo es Helicóptero a control remoto") {
		t.Fatalf("no se identificó el helicóptero en el prompt")
	}
	if !strings.Contains(joined, "precio") || !strings.Contains(joined, "heli") {
		t.Fatalf("faltó alguno de los dos mensajes en el prompt")
	}
}
