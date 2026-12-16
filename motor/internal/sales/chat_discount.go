package sales

import (
	"context"
	"errors"

	"github.com/michiTrader/dropshipper/motor/internal/rules"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const ChatConcessionCOP int64 = 5000

// GrantConcession issues the only negotiated discount, without creating an
// order or asking for customer information. If already granted, return it.
func (s *Service) GrantConcession(ctx context.Context, phone, sku string, units int) (store.ChatDiscount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, err := s.Store.ChatDiscount(ctx, phone); err == nil {
		return d, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return d, err
	}
	p, ok := s.Catalog.Get(sku)
	if !ok || !p.Active {
		return store.ChatDiscount{}, errors.New("producto no identificado")
	}
	offer, ok := p.PriceForQuantity(units)
	if !ok || offer.Price <= ChatConcessionCOP {
		return store.ChatDiscount{}, errors.New("no hay margen para una rebaja autorizada")
	}
	d := store.ChatDiscount{SKU: p.SKU, Units: units, Base: offer.Price, Total: offer.Price - ChatConcessionCOP}
	if p.UnitCost > 0 && d.Total < p.UnitCost*int64(units)+max(0, p.Freight) {
		return store.ChatDiscount{}, errors.New("la rebaja dejaría el pedido por debajo de su costo")
	}
	o, err := s.Store.OpenOrderFor(ctx, phone)
	if err == nil {
		if o.Status != store.OrderDraft {
			return store.ChatDiscount{}, errors.New("el pedido ya está confirmado")
		}
		if o.ProductSKU == sku && o.Units == units {
			floor, err := s.Store.VolumeFloor(ctx, o.ID)
			if err != nil {
				return store.ChatDiscount{}, err
			}
			if floor > d.Total/int64(units) {
				return store.ChatDiscount{}, errors.New("la rebaja está por debajo del mínimo configurado")
			}
			d.OrderID = o.ID
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.ChatDiscount{}, err
	}
	d, err = s.Store.GrantChatDiscount(ctx, phone, d)
	if err != nil {
		return d, err
	}
	if d.OrderID != 0 && o.ID == d.OrderID && o.Status == store.OrderDraft {
		o.Total = d.Total
		if o.Department != "" && o.City != "" {
			zone := s.Zones.Decide(rules.Destination{Department: o.Department, City: o.City, Neighborhood: o.Neighborhood}, o.Total)
			s.applyZone(ctx, &o, zone, p)
		}
		if _, err = s.Store.SaveOrder(ctx, o); err != nil {
			return d, err
		}
	}
	return d, nil
}

// discountedPrice applies the same exact accepted amount, never subtracts the
// concession again. It cannot switch to an unrelated/new order or bundle.
func (s *Service) discountedPrice(ctx context.Context, phone, sku string, units int, orderID, base int64) (int64, store.ChatDiscount, error) {
	d, err := s.Store.ChatDiscount(ctx, phone)
	if errors.Is(err, store.ErrNotFound) {
		return base, store.ChatDiscount{}, nil
	}
	if err != nil {
		return 0, d, err
	}
	if d.SKU != sku || d.Units != units || (d.OrderID != 0 && d.OrderID != orderID) {
		return base, store.ChatDiscount{}, nil
	}
	return d.Total, d, nil
}
