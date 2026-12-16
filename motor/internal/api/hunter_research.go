package api

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/michiTrader/dropshipper/motor/internal/dropi"
	"github.com/michiTrader/dropshipper/motor/internal/dropkiller"
	"github.com/michiTrader/dropshipper/motor/internal/geo"
	"github.com/michiTrader/dropshipper/motor/internal/hunter"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func (s *Server) researchCatalog(parent context.Context, products []dropkiller.Match) {
	client := s.Hub.Dropi()
	if client == nil || len(products) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	catalogCtx, finishCatalog := context.WithTimeout(ctx, 25*time.Second)
	defer finishCatalog()
	for i := range products {
		if catalogCtx.Err() != nil {
			break
		}
		match := &products[i]
		attempt, stop := context.WithTimeout(catalogCtx, 5*time.Second)
		product, err := lookupDropiProduct(attempt, client, *match)
		stop()
		if err != nil || product.ID == "" || product.Country != "" && !colombia(product.Country) {
			continue
		}
		if match.ScopePending && !match.CountryKnown && !colombia(product.Country) {
			continue
		}
		match.ScopePending, match.Research.ScopePending = false, false
		match.Research.DropiVerified = true
		match.DropiProductID = product.ID
		if product.StockKnown {
			match.Stock = product.Stock
		}
		if product.Cost > 0 {
			match.Cost = product.Cost
		}
		if product.SalePrice > 0 {
			match.SalePrice = product.SalePrice
		}
		if image := dropkiller.PublicImageURL(product.Image); image != "" {
			match.Research.Image = image
		}
	}
	s.quoteResearch(ctx, client, products)
}

func lookupDropiProduct(ctx context.Context, client dropi.API, match dropkiller.Match) (dropi.Product, error) {
	if match.DropiProductID != "" {
		product, err := client.Product(ctx, match.DropiProductID)
		if err == nil && product.ID == match.DropiProductID {
			return product, nil
		}
		return dropi.Product{}, errors.New("Dropi no confirmó el ID de la variante")
	}
	finder, ok := client.(interface {
		FindProduct(context.Context, string) (dropi.Product, error)
	})
	if !ok {
		return dropi.Product{}, errors.New("Dropi no permite buscar el producto por nombre")
	}
	return finder.FindProduct(ctx, match.Name)
}

// confirmDropiStatistics reads the selected variant directly, using the ID from
// the search result if the Dropkiller detail omitted its platform identifier.
func (s *Server) confirmDropiStatistics(parent context.Context, match *dropkiller.Match, searchID string) {
	client := s.Hub.Dropi()
	if client == nil {
		return
	}
	id := firstNonEmpty(match.DropiProductID, strings.TrimSpace(searchID))
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	product, err := client.Product(ctx, id)
	if err != nil || product.ID != id || (product.Country != "" && !colombia(product.Country)) {
		return
	}
	nameKey := func(value string) string {
		return strings.ToLower(strings.Join(strings.FieldsFunc(value, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), " "))
	}
	if match.DropiProductID == "" && (nameKey(match.Name) == "" || nameKey(product.Name) != nameKey(match.Name)) {
		return
	}
	match.DropiProductID = id
	match.ScopePending, match.Research.ScopePending = false, false
	match.Research.DropiVerified = true
	if product.Cost > 0 {
		match.Cost = product.Cost
		match.CostSource = "Dropi"
	}
	if product.StockKnown {
		match.Stock = product.Stock
	}
}

func colombia(name string) bool {
	return strings.EqualFold(name, "CO") || strings.EqualFold(name, "COL") || strings.EqualFold(name, "Colombia")
}

func (s *Server) quoteResearch(ctx context.Context, client dropi.API, products []dropkiller.Match) {
	for i := range products {
		match := &products[i]
		if ctx.Err() != nil || match.ScopePending || match.DropiProductID == "" || match.SalePrice <= 0 {
			continue
		}
		attempt, stop := context.WithTimeout(ctx, 4*time.Second)
		quotes, err := s.quoteCandidateRoute(attempt, client, match.Candidate, "Antioquia", "Medellín")
		stop()
		if err != nil {
			continue
		}
		match.Freight = 0
		for _, quote := range quotes {
			if quote.Freight > 0 && (match.Freight == 0 || quote.Freight < match.Freight) {
				match.Freight = quote.Freight
				match.Research.FreightCity = "Medellín · " + quote.Carrier
			}
		}
	}
}

func (s *Server) quoteCandidateRoute(ctx context.Context, client dropi.API, c store.Candidate, dept, city string) ([]dropi.Quote, error) {
	if client == nil {
		return nil, errors.New("conecta Dropi en Conexiones para cotizar")
	}
	if c.DropiProductID == "" || c.SalePrice <= 0 {
		return nil, errors.New("escribe el ID de Dropi y el precio de venta para cotizar")
	}
	destination, ok := geo.Find(dept, city)
	if !ok {
		return nil, errors.New("revisa el departamento y la ciudad de destino")
	}
	config := s.Settings.Get().Dropi
	origin, ok := geo.Find(config.OriginDept, config.OriginCity)
	if !ok && client.Kind() != "mcp" {
		return nil, errors.New("configura la ciudad de origen en Conexiones")
	}
	var originDANE string
	if ok {
		originDANE = origin.DANE7()
	}
	quotes, err := client.Quote(ctx, dropi.QuoteInput{COD: true, Amount: c.SalePrice, OriginDANE: originDANE,
		DestDANE: destination.DANE7(), ProductID: c.DropiProductID, Price: c.SalePrice, Units: 1})
	if err != nil {
		return nil, errors.New("Dropi no confirmó una tarifa para este producto y destino. Puedes ingresar tu estimado.")
	}
	return quotes, nil
}

func (s *Server) rankResearch(products []dropkiller.Match, minSales int) {
	negocio := s.Settings.Get().Negocio
	for _, product := range products {
		r := product.Research
		if !rankableProposal(product, minSales) {
			continue
		}
		// Sales, stock, trend, observed ad views, and projected margin total 100 points.
		score := dropkiller.SignalScore(product)
		r.Assessment = "Faltan datos de costo, precio o flete para estimar la rentabilidad."
		if product.Cost > 0 && product.SalePrice > 0 && product.Freight > 0 {
			verdict := hunter.Evaluate(product.Candidate, negocio.Finanzas, negocio.Cazador)
			cpa := verdict.TargetCPA
			r.TargetCPA = &cpa
			r.Assessment = verdict.Summary
			if estimate := verdict.Estimate; estimate != nil && estimate.AssumedCPA > 0 {
				r.AssumedCPA, r.ExpectedProfit = &estimate.AssumedCPA, &estimate.ExpectedProfit
			}
			score += int(min(15, max(0, cpa)/1500))
		}
		r.Score = score
	}
	sort.SliceStable(products, func(i, j int) bool {
		if a, b := rankableProposal(products[i], minSales), rankableProposal(products[j], minSales); a != b {
			return a
		}
		return products[i].Research.Score > products[j].Research.Score
	})
}

func rankableProposal(p dropkiller.Match, minSales int) bool {
	return !p.ScopePending && p.Stock != 0 && p.Sales7d >= minSales
}
