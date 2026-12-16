package sales

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

const volumeOffer = "volumen"

func (s *Service) SetVolumeFloor(ctx context.Context, id, price int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if price < 0 || price > 1_000_000_000 {
		return errors.New("revisa el mínimo por unidad en COP")
	}
	o, err := s.Store.GetOrder(ctx, id)
	if err != nil {
		return err
	}
	if o.Status != store.OrderDraft {
		return errors.New("el mínimo se puede cambiar mientras el pedido está en borrador")
	}
	return s.Store.SetVolumeFloor(ctx, id, price)
}

// VolumeQuote uses verified inventory and prices controlled by the store.
func (s *Service) VolumeQuote(ctx context.Context, phone, sku string, units int, orderID int64) (int64, error) {
	total, stockErr, err := s.QuoteForChat(ctx, phone, sku, units, orderID)
	if err != nil {
		return 0, err
	}
	if stockErr != nil {
		return 0, stockErr
	}
	return total, nil
}

// QuoteForChat separates the catalog price from availability. A customer may
// ask for the price even when the supplier cannot confirm stock for an order.
func (s *Service) QuoteForChat(ctx context.Context, phone, sku string, units int, orderID int64) (total int64, stockErr, err error) {
	p, ok := s.Catalog.Get(sku)
	if !ok || !p.Active || units < 1 {
		return 0, nil, errors.New("elige un producto activo y una cantidad positiva")
	}
	floor := int64(0)
	if orderID != 0 {
		o, err := s.Store.GetOrder(ctx, orderID)
		if err != nil || o.Phone != phone || o.ProductSKU != p.SKU {
			return 0, nil, errors.New("el pedido no coincide con el cliente y el producto")
		}
		floor, err = s.Store.VolumeFloor(ctx, o.ID)
		if err != nil {
			return 0, nil, err
		}
	}
	offer, ok := p.PriceForQuantity(units)
	if !ok {
		return 0, nil, errors.New("falta una oferta válida para esta cantidad")
	}
	if floor > 0 && int64(units) > math.MaxInt64/floor {
		return 0, nil, errors.New("el total excede el rango de precios")
	}
	total, _, err = s.discountedPrice(ctx, phone, p.SKU, units, orderID, max(offer.Price, floor*int64(units)))
	if err != nil {
		return 0, nil, err
	}
	if floor > 0 && total < floor*int64(units) {
		return 0, nil, errors.New("la rebaja está por debajo del mínimo configurado")
	}
	return total, s.checkVolumeStock(ctx, p, units), nil
}

func (s *Service) checkVolumeStock(ctx context.Context, p catalog.Product, units int) error {
	if p.DropiProductID == "" || s.Dropi == nil {
		return errors.New("stock sin verificar: falta vincular el producto con Dropi")
	}
	client := s.Dropi()
	if client == nil {
		return errors.New("Dropi está desconectado")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	stock, err := client.Product(ctx, p.DropiProductID)
	if err != nil || !stock.StockKnown || stock.Variations > 0 {
		return errors.New("Dropi no confirmó stock para esta referencia exacta")
	}
	if stock.Stock < int64(units) {
		return fmt.Errorf("Dropi confirma %d unidades disponibles, por debajo de las %d solicitadas", stock.Stock, units)
	}
	return nil
}

func (s *Service) VerifyVolumeOrder(ctx context.Context, o store.Order) error {
	floor, err := s.Store.VolumeFloor(ctx, o.ID)
	if err != nil {
		return err
	}
	if o.OfferID != volumeOffer && floor == 0 {
		return nil
	}
	p, ok := s.Catalog.Get(o.ProductSKU)
	if !ok || !p.Active || o.Units < 1 || o.Total < 1 {
		return errors.New("el pedido de volumen requiere producto activo, cantidad y total")
	}
	if floor > o.Total/int64(o.Units) {
		return errors.New("la cotización quedó por debajo del mínimo configurado")
	}
	return s.checkVolumeStock(ctx, p, o.Units)
}
