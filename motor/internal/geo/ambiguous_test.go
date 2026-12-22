package geo

import "testing"

func TestAmbiguous(t *testing.T) {
	for _, city := range []string{"", "Medellín", "medellin", "Bogotá", "Cali"} {
		if Ambiguous(city) {
			t.Errorf("%q no es ambiguo", city)
		}
	}
	for _, city := range []string{"La Unión", "la union", "Armenia", "San Pedro"} {
		if !Ambiguous(city) {
			t.Errorf("%q existe en varios departamentos", city)
		}
	}
}