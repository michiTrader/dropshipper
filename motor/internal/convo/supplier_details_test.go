package convo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/dropi"
)

type supplierDropi struct {
	dropi.API
	checkedID string
}

func (d *supplierDropi) Product(_ context.Context, id string) (dropi.Product, error) {
	d.checkedID = id
	return dropi.Product{ID: id, Name: "Pizarra", Details: "Medidas: 30 × 20 cm. Incluye soporte USB."}, nil
}

func TestSellerLooksUpSupplierMeasurementsForLinkedID(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	ctx := t.Context()
	client := &supplierDropi{}
	r.sv.Dropi = func() dropi.API { return client }
	const phone = "sim-medidas-dropi"
	product := catalog.Product{SKU: "PIZARRA", Name: "Pizarra LED", DropiProductID: "421", Active: true,
		Offers: []catalog.Offer{{ID: "1x", Units: 1, Price: 89900}}}
	if _, err := r.sv.Catalog.Save(ctx, product); err != nil {
		t.Fatal(err)
	}
	r.llm.push(text("La pizarra mide 30 × 20 cm."))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "¿Cuánto mide la pizarra?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	if client.checkedID != "421" || len(r.llm.seen) != 1 {
		t.Fatalf("consultas: Dropi %q, IA %d", client.checkedID, len(r.llm.seen))
	}
	messages := r.llm.seen[0].Messages
	if len(messages) < 3 || !strings.Contains(messages[1].Content, "Medidas: 30 × 20 cm.") || messages[len(messages)-1].Content != "¿Cuánto mide la pizarra?" {
		t.Fatal("el modelo debe recibir la ficha del ID vinculado y la pregunta original")
	}
	if out := lastOut(t, r.st, phone); len(out) != 1 || !strings.Contains(out[0].Body, "30 × 20 cm") {
		t.Fatalf("respuesta: %+v", out)
	}
}
