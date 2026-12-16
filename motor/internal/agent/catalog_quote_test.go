package agent

import "testing"

func TestRequestedQuantityIgnoresMoneyAndAd(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"Hola, vi el anuncio del helicóptero. ¿Me regalas información?\n[Llegó desde el anuncio: 1 por solo $59.900. Lleva 2 por $109.900. Promoción navideña]", 0},
		{"¿La promoción de 2 por $109.900 sigue?", 2},
		{"¿La oferta por $109.900 sigue?", 0},
		{"¿La oferta por 109.900 sigue?", 0},
		{"¿La oferta por 109 mil sigue?", 0},
		{"¿La oferta por 109 900 pesos sigue?", 0},
		{"¿Cuánto por 2?", 2},
		{"Precio de las dos", 2},
		{"Quiero 109 unidades", 109},
		{"¿Cuánto por 3 helicópteros?\n[Llegó desde el anuncio: Lleva 2 por $109.900]", 3},
	} {
		if got := requestedQuantity(tc.text); got != tc.want {
			t.Errorf("requestedQuantity(%q) = %d; want %d", tc.text, got, tc.want)
		}
	}
}
