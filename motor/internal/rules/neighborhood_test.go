package rules

import (
	"path/filepath"
	"testing"
)

func TestNeedsNeighborhood(t *testing.T) {
	z, err := LoadZones(filepath.Join("..", "..", "knowledge", "zonas.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if z.NeedsNeighborhood("Medellín") || z.NeedsNeighborhood("") {
		t.Fatal("sin reglas de barrio no hay que pedirlo")
	}
	if err := z.SetBarrio("Medellín", "La Candelaria", RiskRed); err != nil {
		t.Fatal(err)
	}
	if !z.NeedsNeighborhood("medellin") || z.NeedsNeighborhood("Cali") {
		t.Fatal("el barrio solo se pide en la ciudad con regla")
	}
}