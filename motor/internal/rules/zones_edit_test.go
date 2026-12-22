package rules

import (
	"path/filepath"
	"testing"
)

func TestZoneDocReplaceAndDoc(t *testing.T) {
	z, err := LoadZones(filepath.Join("..", "..", "knowledge", "zonas.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	doc := z.Doc()
	dept := doc.Departamentos["risaralda"]
	dept.Riesgo = RiskRed
	doc.Departamentos["risaralda"] = dept
	if doc.Barrios == nil {
		doc.Barrios = map[string]string{}
	}
	doc.Barrios["medellin|la candelaria"] = RiskRed
	if err := z.Replace(doc); err != nil {
		t.Fatal(err)
	}
	if d := z.Decide(Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != RiskRed || d.Policy != PayFullAdvance || d.AdvanceAmount != 100000 {
		t.Fatalf("Risaralda: %+v", d)
	}
	if d := z.Decide(Destination{Department: "Antioquia", City: "Medellín", Neighborhood: "La Candelaria"}, 100000); d.Risk != RiskRed {
		t.Fatalf("barrio: %+v", d)
	}
	if !z.NeedsNeighborhood("Medellín") {
		t.Fatal("la regla de barrio debía activar la pregunta")
	}
	again := z.Doc()
	if again.Departamentos["risaralda"].Riesgo != RiskRed || again.Barrios["medellin|la candelaria"] != RiskRed {
		t.Fatalf("Doc no refleja los cambios: %+v", again)
	}
	bad := z.Doc()
	bad.Politicas[RiskNormal] = Policy{Pago: "raro"}
	if err := z.Replace(bad); err == nil {
		t.Fatal("aceptó una política con pago desconocido")
	}
	bad = z.Doc()
	bad.Politicas[RiskFar] = Policy{Pago: PayPartial, AnticipoPorcentaje: 1.5}
	if err := z.Replace(bad); err == nil {
		t.Fatal("aceptó un anticipo mayor que 100%")
	}
	if d := z.Decide(Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != RiskRed {
		t.Fatalf("un reemplazo inválido cambió las reglas: %+v", d)
	}
}
