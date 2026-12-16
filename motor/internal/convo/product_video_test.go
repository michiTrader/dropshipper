package convo

import (
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestSellerSendsEnabledVideoAfterPreviousUnavailableReply(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	ctx := t.Context()
	const phone, sku = "sim-video-pizarra", "PIZARRA"
	p := catalog.Product{SKU: sku, Name: "Pizarra LED", Active: true, Offers: []catalog.Offer{{ID: "1x", Units: 1, Price: 89900}}}
	if _, err := r.sv.Catalog.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SaveProductRow(ctx, store.ProductRow{SKU: sku, Active: true, Data: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.AddProductMedia(ctx, sku, store.ProductMedia{Name: "pizarra.mp4", MIME: "video/mp4"}, []byte("test content")); err != nil {
		t.Fatal(err)
	}
	say := func(message string) store.Message {
		t.Helper()
		if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: message, Simulated: true}); err != nil {
			t.Fatal(err)
		}
		r.eng.Reply(ctx, phone)
		out := lastOut(t, r.st, phone)
		if len(out) != 1 {
			t.Fatalf("respuesta: %+v", out)
		}
		return out[0]
	}
	if result := say("¿Tienes un video de la pizarra?"); result.Kind == "video" || !strings.Contains(result.Body, "no tengo un video") {
		t.Fatalf("no se debe enviar un video desactivado: %+v", result)
	}
	if err := r.st.EditProductMedia(ctx, sku, 1, "", true); err != nil {
		t.Fatal(err)
	}
	if result := say("¿Me mandas el video?"); result.Kind != "video" || result.MediaPath != "producto:PIZARRA:1" {
		t.Fatalf("video enviado: %+v", result)
	}
	if len(r.llm.seen) != 0 {
		t.Fatal("una solicitud directa con un video activo debe resolverse desde el catálogo")
	}
}
