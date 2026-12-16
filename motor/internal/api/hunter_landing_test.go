package api

import (
	"bytes"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestLandingRendersSavedOfferAndRestockAction(t *testing.T) {
	c := store.Candidate{Name: "Lámpara <portátil>", SalePrice: 130000, Cost: 58000, Freight: 25000, Stock: 0, StockCheck: "confirmado"}
	copy := landingCopy{Headline: "Ilumina tu escritorio", Intro: "Lámpara portátil"}
	var html bytes.Buffer
	if err := candidateLandingTemplate.Execute(&html, landingData(c, copy, "", "+573001112233")); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"$130.000 COP", "Consultar reposición por WhatsApp", "https://wa.me/573001112233?text=", "&lt;portátil&gt;"} {
		if !strings.Contains(html.String(), expected) {
			t.Errorf("landing omits %q", expected)
		}
	}
	if strings.Contains(html.String(), "58000") || strings.Contains(html.String(), "25000") {
		t.Error("landing exposes internal costs")
	}
	c.StockCheck = "sin_confirmar"
	if page := landingData(c, copy, "", ""); page.Availability != "" || page.WhatsApp != "" {
		t.Fatalf("unknown availability or missing contact rendered as confirmed: %+v", page)
	}
}
