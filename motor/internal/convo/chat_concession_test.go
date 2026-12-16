package convo

import (
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/sales"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestChatConcessionStaysAtFinalPriceAndCarriesIntoDraft(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	ctx := t.Context()
	const phone = "sim-rebaja"
	const sku = "HELI"
	_, err := r.sv.Catalog.Save(ctx, catalog.Product{SKU: sku, Name: "Helicóptero RC", Active: true, UnitCost: 20000, Freight: 16564,
		Offers: []catalog.Offer{{ID: "x1", Units: 1, Price: 59900}, {ID: "x2", Units: 2, Price: 109900}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.EnsureContact(ctx, phone, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "Precio de un helicóptero"}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Muy caro", "¿Me lo bajas más?"} {
		if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: text, Simulated: true}); err != nil {
			t.Fatal(err)
		}
		r.eng.Reply(ctx, phone)
		var reply string
		for _, m := range lastOut(t, r.st, phone) {
			reply += m.Body + " "
		}
		if !strings.Contains(reply, "$54.900") || !strings.Contains(reply, "$5.000") || strings.Contains(reply, "$49.900") || strings.Contains(reply, "correo") {
			t.Fatalf("unexpected quote: %s", reply)
		}
	}
	if orders, err := r.st.OrdersFor(ctx, phone); err != nil || len(orders) != 0 {
		t.Fatalf("quote created an order: %v %v", orders, err)
	}
	draft, err := r.sv.UpsertDraft(ctx, phone, sales.DraftInput{ProductSKU: sku, OfferID: "x1"})
	if err != nil || draft.Total != 54900 {
		t.Fatalf("draft lost promised price: %+v %v", draft, err)
	}
	draft, err = r.sv.UpsertDraft(ctx, phone, sales.DraftInput{ProductSKU: sku, OfferID: "x1"})
	if err != nil || draft.Total != 54900 {
		t.Fatalf("reapplying price changed discount: %+v %v", draft, err)
	}
}

func TestPrivacyRecoveryAfterDryReply(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	ctx := t.Context()
	const phone = "sim-desconfianza"
	if _, err := r.st.EnsureContact(ctx, phone, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirOut, Sender: store.SenderAI, Body: "¿Me das tu correo y dirección?", Status: "simulado"}); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "No", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	var reply string
	for _, m := range lastOut(t, r.st, phone) {
		reply += m.Body + " "
	}
	if !strings.Contains(reply, "No necesitas compartir tus datos") || !strings.Contains(reply, "envío es gratis") || !strings.Contains(reply, "pagas al recibir") || strings.Contains(reply, "?") {
		t.Fatalf("unexpected recovery: %s", reply)
	}
	if len(r.llm.seen) != 0 {
		t.Fatal("privacy recovery should not hand the turn back to the model")
	}
}
