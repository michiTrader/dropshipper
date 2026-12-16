package convo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/sales"
)

func TestSellerDoesNotQuoteAdPricesAsQuantities(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := t.Context()
	r.eng.Debounce = time.Hour
	const phone = "sim-helicoptero-anuncio"
	r.sv.Dropi = func() dropi.API { return volumeDropi{stock: 200} }
	_, err := r.sv.Catalog.Save(ctx, catalog.Product{SKU: "HELICOPTERO", Name: "Helicóptero volador inteligente", DropiProductID: "123", Active: true, Offers: []catalog.Offer{
		{ID: "x1", Units: 1, Price: 59900},
		{ID: "x2", Units: 2, Price: 109900},
		{ID: "x3mas", Units: 3, Minimum: true, UnitPrice: 52900},
	}})
	if err != nil {
		t.Fatal(err)
	}
	const ad = "\n[Llegó desde el anuncio: Helicóptero. ¡Aprovecha la promo!\n1 por solo $59.900.\n¡Lleva 2 por $109.900! Promoción navideña.]"
	for _, body := range []string{"Hola, vi el anuncio del helicóptero. ¿Me regalas información?" + ad, "¿Qué precio tiene?"} {
		r.llm.push(text("Tenemos una unidad por $59.900 y dos por $109.900."))
		if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: body, Simulated: true}); err != nil {
			t.Fatal(err)
		}
		r.eng.Reply(ctx, phone)
		out := lastOut(t, r.st, phone)
		if len(out) == 0 || !strings.Contains(out[0].Body, "$109.900") || strings.Contains(out[0].Body, "109 unidades") {
			t.Fatalf("respuesta incorrecta a %q: %+v", body, out)
		}
	}
	if len(r.llm.seen) != 2 {
		t.Fatalf("el anuncio activó una cotización automática: %d llamadas", len(r.llm.seen))
	}
	for _, call := range r.llm.seen {
		for _, msg := range call.Messages {
			if msg.Role == "user" && strings.Contains(msg.Content, "Llegó desde el anuncio") {
				t.Fatal("el contexto publicitario llegó como mensaje del cliente")
			}
		}
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "¿Cuánto por 2?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	out := lastOut(t, r.st, phone)
	if len(out) != 1 || !strings.Contains(out[0].Body, "$109.900") || !strings.Contains(out[0].Body, "2 unidades") {
		t.Fatalf("combo explícito: %+v", out)
	}
}

func TestSellerKeepsQuantityForCurrentCatalogOffer(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := t.Context()
	r.eng.Debounce = time.Hour
	phone := "sim-pizarra-cotizacion"
	r.sv.Dropi = func() dropi.API { return volumeDropi{stock: 10} }
	p := catalog.Product{SKU: "PIZARRA", Name: "Pizarra LED", DropiProductID: "123", Active: true, Offers: []catalog.Offer{
		{ID: "x1", Units: 1, Price: 89900},
		{ID: "x2", Units: 2, Price: 169900},
		{ID: "x3mas", Units: 3, Minimum: true, UnitPrice: 79900},
	}}
	save := func() {
		t.Helper()
		if _, err := r.sv.Catalog.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	say := func(message, wantTotal, wantUnit string) {
		t.Helper()
		if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: message, Simulated: true}); err != nil {
			t.Fatal(err)
		}
		r.eng.Reply(ctx, phone)
		out := lastOut(t, r.st, phone)
		if len(out) != 1 || !strings.Contains(out[0].Body, wantTotal) || !strings.Contains(out[0].Body, wantUnit) {
			t.Fatalf("%q recibió %+v; esperaba %s y %s", message, out, wantTotal, wantUnit)
		}
	}
	save()
	say("¿Precio de las dos pizarras?", "$169.900", "$84.950 cada una")
	say("Precio de las dos", "$169.900", "$84.950 cada una")
	say("¿Cuánto por 3 pizarras?", "$239.700", "$79.900 cada una")
	say("¿Cuánto sería cada una?", "$239.700", "$79.900 cada una")
	say("¿Hay algina oferta?", "$239.700", "$79.900 cada una")
	p.Offers[2].UnitPrice = 74900
	save()
	say("¿Cuánto la deja?", "$224.700", "$74.900 cada una")
	say("¿Cuánto por 5?", "$374.500", "$74.900 cada una")
	if len(r.llm.seen) != 0 {
		t.Fatal("el precio directo debe venir del catálogo sin depender del modelo")
	}
}

type volumeDropi struct {
	dropi.API
	stock int64
}

func (d volumeDropi) Product(context.Context, string) (dropi.Product, error) {
	return dropi.Product{Stock: d.stock, StockKnown: true}, nil
}

func TestVolumeQuoteChecksStockAndOrderFloor(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := t.Context()
	phone := "sim-volumen"
	p := r.sv.Catalog.Default()
	p.DropiProductID = "123"
	p.Active = true
	if _, err := r.sv.Catalog.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	r.sv.Dropi = func() dropi.API { return volumeDropi{stock: 10} }
	if _, err := r.sv.VolumeQuote(ctx, phone, p.SKU, 20, 0); err == nil {
		t.Fatal("cotizó por encima del stock")
	}
	if _, err := r.st.EnsureContact(ctx, phone, "Prueba", true); err != nil {
		t.Fatal(err)
	}
	current, err := r.sv.UpsertDraft(ctx, phone, sales.DraftInput{ProductSKU: p.SKU, Quantity: 2})
	if err != nil {
		t.Fatal(err)
	}
	floor := current.Total/2 + 1000
	if err := r.sv.SetVolumeFloor(ctx, current.OrderID, floor); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sv.VolumeQuote(ctx, "otro-cliente", p.SKU, 2, current.OrderID); err == nil {
		t.Fatal("cotizó usando el mínimo de otro cliente")
	}
	if ret, err := r.sv.VolumeQuote(ctx, phone, p.SKU, 2, current.OrderID); err != nil || ret != floor*2 {
		t.Fatalf("cotización: %d (%v)", ret, err)
	}
}
