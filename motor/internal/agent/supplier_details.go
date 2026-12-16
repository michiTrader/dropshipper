package agent

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
)

var asksProductDetails = regexp.MustCompile(`\b(?:medidas?|dimensiones?|tamanos?|mide[n]?|ancho|alto|largo|peso|pesa[n]?|material(?:es)?|especificaciones|caracteristicas|capacidad|contenido|incluye[n]?|trae[n]?|voltaje|potencia)\b`)
var asksUnnamedMeasures = regexp.MustCompile(`\b(?:medidas?|dimensiones?|tamanos?|cuanto mide[n]?|que (?:ancho|alto|largo|peso))\b`)

func (s *Seller) supplierDetails(ctx context.Context, p catalog.Product) (string, error) {
	if p.DropiDetails != "" {
		return catalog.CleanSupplierDetails(p.DropiDetails), nil
	}
	if p.DropiProductID == "" {
		return "", errors.New("la ficha del proveedor no está disponible para este producto")
	}
	read := s.ReadSupplierProduct
	if read == nil {
		if s.Sales == nil || s.Sales.Dropi == nil {
			return "", errors.New("Dropi no está conectado")
		}
		client := s.Sales.Dropi()
		if client == nil {
			return "", errors.New("Dropi no está conectado")
		}
		read = client.Product
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	detail, err := read(ctx, p.DropiProductID)
	if err != nil {
		return "", errors.New("no se pudo consultar la ficha del proveedor de Dropi")
	}
	return catalog.CleanSupplierDetails(detail.Details), nil
}
