package hunter

import (
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

var fin = config.FinanzasConf{TasaDevolucion: 0.25, TRM: 4000, MargenSeguridad: 0.30, TasaConfirmacion: 0.85}
var rl = config.CazadorConf{MinVentas7d: 10, CPAMinimo: 15000}

func cand(cost, price, freight, stock int64, sales, ads int) store.Candidate {
	return store.Candidate{Name: "x", Cost: cost, SalePrice: price, Freight: freight, Stock: stock, Sales7d: sales, Advertisers: ads}
}

func find(v Verdict, name string) *Check {
	for i := range v.Checks {
		if v.Checks[i].Name == name {
			return &v.Checks[i]
		}
	}
	return nil
}

func TestMissingData(t *testing.T) {
	if v := Evaluate(cand(0, 0, 0, -1, -1, -1), fin, rl); v.Level != Missing {
		t.Fatalf("sin costo ni precio debe pedir datos: %+v", v)
	}
}

func TestGoodProduct(t *testing.T) {
	v := Evaluate(cand(25000, 119900, 16000, 120, 40, -1), fin, rl)
	if v.Level != Good {
		t.Fatalf("producto sano debía ser bueno: %+v", v)
	}
	if v.TargetCPA < rl.CPAMinimo || v.ProfitIfDelivered != 119900-25000-16000 {
		t.Fatalf("cuentas: %+v", v)
	}
}

func TestEstimateUsesCurrentPriceForEveryAmount(t *testing.T) {
	finance := fin
	finance.TasaDevolucion = .20
	c := cand(80_000, 105_000, 18_650, 117, 42, -1)
	old := Evaluate(c, finance, rl)
	c.SalePrice = 139_900
	current := Evaluate(c, finance, rl)

	if current.ProfitIfDelivered != 41_250 || current.BreakEvenCPA != 25_540 {
		t.Fatalf("incorrect subtotal or CPA de equilibrio: %+v", current)
	}
	want := Estimate{ReturnRate: .20, ReturnImpact: -15_710, AssumedCPA: 15_000, ExpectedProfit: 10_540}
	if current.Estimate == nil || *current.Estimate != want {
		t.Fatalf("estimate at the current price: got %+v, want %+v", current.Estimate, want)
	}
	if old.Estimate == nil || old.Estimate.ExpectedProfit != -17_380 {
		t.Fatalf("estimate at the previous price: %+v", old.Estimate)
	}
	c.Freight = 0
	if Evaluate(c, finance, rl).Estimate != nil {
		t.Fatal("a missing freight quote must not produce a simulated profit")
	}
}

func TestMinimumPriceMatchesFinancialVerdict(t *testing.T) {
	c := cand(58000, 0, 25000, 0, 40, -1)
	price := Evaluate(c, fin, rl).MinimumPrice
	if price <= c.Cost+c.Freight {
		t.Fatalf("expected a price covering freight, returns and marketing, got %d", price)
	}
	c.SalePrice = price - 1
	if check := find(Evaluate(c, fin, rl), "Ganancia"); check.State != StBad {
		t.Fatalf("price below threshold passed: %+v", check)
	}
	c.SalePrice = price
	v := Evaluate(c, fin, rl)
	if find(v, "Ganancia").State != StOK || v.Level != Bad {
		t.Fatalf("financial threshold should pass while stock still blocks the verdict: %+v", v)
	}
	c.Freight = 0
	if v := Evaluate(c, fin, rl); v.MinimumPrice != 0 {
		t.Fatalf("missing freight must not produce a price: %+v", v)
	}
}

func TestLosesMoneyEvenIfDelivered(t *testing.T) {
	v := Evaluate(cand(60000, 70000, 16000, 100, 50, -1), fin, rl)
	if v.Level != Bad || find(v, "Ganancia").State != StBad || !strings.Contains(find(v, "Ganancia").Detail, "pierdes") {
		t.Fatalf("debía rechazarse por perder dinero: %+v", v)
	}
}

func TestThinMarginLeavesNoRoomForAds(t *testing.T) {
	// Wins ~8k per delivery: after returns and safety there is nothing for ads.
	v := Evaluate(cand(45000, 69900, 16000, 100, 50, -1), fin, rl)
	if v.Level != Bad || find(v, "Ganancia").State != StBad {
		t.Fatalf("margen mínimo para anuncios: %+v", v)
	}
}

func TestUnknownsMakeItDoubtfulNotGood(t *testing.T) {
	v := Evaluate(cand(25000, 89900, 16000, -1, -1, -1), fin, rl)
	if v.Level != Doubtful {
		t.Fatalf("con datos desconocidos nunca es 'bueno': %+v", v)
	}
	if find(v, "Demanda").State != StUnknown || find(v, "Stock").State != StUnknown {
		t.Fatalf("debe marcar lo que no sabe: %+v", v.Checks)
	}
}

func TestNoStockIsBad(t *testing.T) {
	if v := Evaluate(cand(25000, 89900, 16000, 0, 40, -1), fin, rl); v.Level != Bad {
		t.Fatalf("sin stock: %+v", v)
	}
}

func TestLowDemandAndCrowding(t *testing.T) {
	r := rl
	r.MaxAnunciantes = 20
	v := Evaluate(cand(25000, 89900, 16000, 100, 3, 80), fin, r)
	if v.Level != Doubtful || find(v, "Demanda").State != StWarn || find(v, "Competencia").State != StWarn {
		t.Fatalf("poca demanda y saturado: %+v", v)
	}
	// Competition is not checked when the owner sets no limit.
	if find(Evaluate(cand(25000, 89900, 16000, 100, 30, 80), fin, rl), "Competencia") != nil {
		t.Fatal("sin límite no se revisa la competencia")
	}
}

func TestMissingFreightWarns(t *testing.T) {
	v := Evaluate(cand(25000, 89900, 0, 100, 40, -1), fin, rl)
	if v.Level != Doubtful || find(v, "Flete") == nil {
		t.Fatalf("sin flete debe avisar: %+v", v)
	}
}
