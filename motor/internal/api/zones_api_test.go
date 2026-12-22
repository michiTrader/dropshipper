package api

import (
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/rules"
)

func TestZonesEditorSaveTesterAndUndo(t *testing.T) {
	e := newEnv(t, "")
	if r := e.do("POST", "/api/zonas/consultar", map[string]any{"ciudad": "Medellín"}); r.Code != 200 || r.json(t)["politica_pago"] != "contraentrega" {
		t.Fatalf("consulta inicial: %d %s", r.Code, r.Body)
	}
	get := e.do("GET", "/api/zonas", nil)
	if get.Code != 200 {
		t.Fatalf("GET zonas: %d %s", get.Code, get.Body)
	}
	out := get.json(t)
	if out["puede_deshacer"] == true {
		t.Fatal("no debía haber nada que deshacer")
	}
	cfg := out["config"].(map[string]any)
	ris := cfg["departamentos"].(map[string]any)["risaralda"].(map[string]any)
	ris["riesgo"] = rules.RiskRed
	barrios, ok := cfg["barrios"].(map[string]any)
	if !ok {
		barrios = map[string]any{}
		cfg["barrios"] = barrios
	}
	barrios["medellin|la candelaria"] = rules.RiskRed
	cfg["politicas"].(map[string]any)[rules.RiskFar].(map[string]any)["anticipo_porcentaje"] = 0.3
	if r := e.do("PUT", "/api/zonas", cfg); r.Code != 200 {
		t.Fatalf("guardar zonas: %d %s", r.Code, r.Body)
	}
	for _, q := range []map[string]any{
		{"departamento": "Risaralda", "ciudad": "Pereira"},
		{"ciudad": "Pereira"},
	} {
		r := e.do("POST", "/api/zonas/consultar", q)
		if r.Code != 200 || r.json(t)["politica_pago"] != rules.PayFullAdvance {
			t.Fatalf("consulta tras guardar (%v): %d %s", q, r.Code, r.Body)
		}
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != rules.RiskRed || d.Policy != rules.PayFullAdvance {
		t.Fatalf("el motor de ventas no ve las reglas nuevas: %+v", d)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Antioquia", City: "Medellín", Neighborhood: "La Candelaria"}, 100000); d.Risk != rules.RiskRed {
		t.Fatalf("regla de barrio no aplicada: %+v", d)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Casanare", City: "Yopal"}, 100000); d.Policy != rules.PayCOD {
		t.Fatalf("Yopal sigue normal: %+v", d)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Chocó", City: "Quibdó"}, 100000); d.Risk != rules.RiskFar || d.AdvanceAmount != 30000 {
		t.Fatalf("Quibdó con nuevo anticipo: %+v", d)
	}
	if out := e.do("GET", "/api/zonas", nil).json(t); out["puede_deshacer"] != true {
		t.Fatal("debía habilitar deshacer")
	}
	bad := e.do("GET", "/api/zonas", nil).json(t)["config"].(map[string]any)
	bad["departamentos"].(map[string]any)["risaralda"].(map[string]any)["riesgo"] = "peligroso"
	if r := e.do("PUT", "/api/zonas", bad); r.Code < 400 {
		t.Fatalf("aceptó un riesgo inválido: %d %s", r.Code, r.Body)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != rules.RiskRed {
		t.Fatal("un guardado inválido cambió las reglas")
	}
	raw, err := e.srv.Store.GetSetting(t.Context(), zonasKey)
	if err != nil || raw == "" {
		t.Fatalf("no se guardaron las reglas: %v", err)
	}
	fresh, err := rules.LoadZones("../../knowledge/zonas.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reloaded := &Server{Store: e.srv.Store, Zones: fresh}
	if err := reloaded.RestoreZones(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d := fresh.Decide(rules.Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != rules.RiskRed {
		t.Fatalf("RestoreZones no aplicó lo guardado: %+v", d)
	}
	if r := e.do("POST", "/api/zonas/deshacer", nil); r.Code != 200 {
		t.Fatalf("deshacer: %d %s", r.Code, r.Body)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != rules.RiskNormal || d.Policy != rules.PayCOD {
		t.Fatalf("no volvió a la regla anterior: %+v", d)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Chocó", City: "Quibdó"}, 100000); d.AdvanceAmount != 20000 {
		t.Fatalf("el anticipo anterior no volvió: %+v", d)
	}
	if r := e.do("POST", "/api/zonas/deshacer", nil); r.Code != 200 {
		t.Fatalf("rehacer: %d %s", r.Code, r.Body)
	}
	if d := e.srv.Sales.Zones.Decide(rules.Destination{Department: "Risaralda", City: "Pereira"}, 100000); d.Risk != rules.RiskRed {
		t.Fatalf("no se rehizo: %+v", d)
	}
}
