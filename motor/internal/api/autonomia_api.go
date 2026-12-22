package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/michiTrader/dropshipper/motor/internal/geo"
	"github.com/michiTrader/dropshipper/motor/internal/rules"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// simulateAutoApproval tells the owner whether an order like this one would be
// approved automatically, using the same rules the engine applies.
func (s *Server) simulateAutoApproval(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductSKU   string `json:"producto_sku"`
		OfferID      string `json:"oferta_id"`
		Department   string `json:"departamento"`
		City         string `json:"ciudad"`
		Neighborhood string `json:"barrio"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, errors.New("revisa los datos de la prueba"))
		return
	}
	p, ok := s.Catalog.Get(strings.TrimSpace(in.ProductSKU))
	if !ok {
		p = s.Catalog.Default()
	}
	if p.SKU == "" || len(p.Offers) == 0 {
		writeErr(w, errors.New("no hay productos con ofertas para probar"))
		return
	}
	offer := p.Offers[0]
	for _, o := range p.Offers {
		if o.Highlight {
			offer = o
			break
		}
	}
	if id := strings.TrimSpace(in.OfferID); id != "" {
		if o, ok := p.Offer(id); ok {
			offer = o
		}
	}
	city, dept := strings.TrimSpace(in.City), strings.TrimSpace(in.Department)
	if dept == "" && city != "" && !geo.Ambiguous(city) {
		if m, ok := geo.Find("", city); ok {
			dept, city = m.Department, m.Name
		}
	}
	zone := s.Zones.Decide(rules.Destination{Department: dept, City: city, Neighborhood: strings.TrimSpace(in.Neighborhood)}, offer.Price)
	order := store.Order{ProductSKU: p.SKU, Units: offer.Units, Total: offer.Price, PaymentPolicy: zone.Policy, Risk: zone.Risk, AdvanceAmount: zone.AdvanceAmount, CODAmount: zone.CODAmount}
	writeJSON(w, 200, map[string]any{
		"producto": p.Name, "oferta": offer.Label, "unidades": offer.Units, "total": offer.Price,
		"envio": zone, "aprobacion": s.Sales.PreviewAutoApproval(order),
	})
}
