package store

import (
	"context"
	"testing"
)

func TestCandidateStockAlertsOnlyOnConfirmedRestock(t *testing.T) {
	s, err := OpenPath(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	c, err := s.SaveCandidate(ctx, Candidate{Name: "Producto", DropiProductID: "123", Stock: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordCandidateStock(ctx, c, "no_encontrado", -1); err != nil {
		t.Fatal(err)
	}
	current, err := s.GetCandidate(ctx, c.ID)
	if err != nil || current.Stock != 0 || current.StockCheck != "no_encontrado" {
		t.Fatalf("missing listing must preserve the last count: %+v %v", current, err)
	}
	alerts, err := s.OpenAlerts(ctx)
	if err != nil || len(alerts) != 0 {
		t.Fatalf("unexpected alerts: %+v %v", alerts, err)
	}
	for _, qty := range []int64{7, 6} {
		if err := s.RecordCandidateStock(ctx, c, "confirmado", qty); err != nil {
			t.Fatal(err)
		}
	}
	c.SalePrice = 130000
	current, err = s.SaveCandidate(ctx, c)
	if err != nil || current.Stock != 6 || current.SalePrice != 130000 {
		t.Fatalf("saving an older form must preserve verified stock: %+v %v", current, err)
	}
	alerts, err = s.OpenAlerts(ctx)
	if err != nil || len(alerts) != 1 || alerts[0].Kind != "stock_repuesto" {
		t.Fatalf("expected one restock alert: %+v %v", alerts, err)
	}
}
