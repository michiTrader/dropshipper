package agent

import (
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
)

func TestNamedProductAcceptsDistinctiveWordsAndShortForms(t *testing.T) {
	products := []catalog.Product{
		{SKU: "HELI", Name: "Helicóptero a control remoto"},
		{SKU: "PIZARRA", Name: "Pizarra LED"},
		{SKU: "BICI", Name: "Bicicleta todo terreno"},
	}
	for _, tc := range []struct{ text, sku string }{
		{"precio heli", "HELI"},
		{"cuanto vale el heli", "HELI"},
		{"Hola, necesito tres helicópteros", "HELI"},
		{"quiero una bici", "BICI"},
		{"precio de la pizarra", "PIZARRA"},
		{"precio", ""},
		{"hola, info de las gomitas", ""},
		{"esta bien, gracias", ""},
		{"el control no funciona", ""},
	} {
		got, found := namedProduct(tc.text, products)
		if tc.sku == "" {
			if found {
				t.Errorf("%q identificó %q sin deber", tc.text, got.SKU)
			}
			continue
		}
		if !found || got.SKU != tc.sku {
			t.Errorf("%q => %q (%v); quiero %s", tc.text, got.SKU, found, tc.sku)
		}
	}
	// A common word that starts like a product name must not select it.
	estante := []catalog.Product{{SKU: "EST", Name: "Estante organizador"}}
	if got, found := namedProduct("esta bien, gracias", estante); found {
		t.Fatalf("una palabra común identificó %q", got.Name)
	}
	// Two products matching by the same short form must not guess.
	two := []catalog.Product{{SKU: "A", Name: "Helicóptero rojo"}, {SKU: "B", Name: "Helicóptero azul"}}
	if got, found := namedProduct("precio heli", two); !found || got.SKU != "" {
		t.Fatalf("producto ambiguo: %+v, %v", got, found)
	}
}
