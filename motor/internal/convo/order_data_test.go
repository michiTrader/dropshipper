package convo

import (
	"context"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/sales"
)

// The customer is only asked for name, city and address: the department comes
// from DIVIPOLA, the phone from WhatsApp and the email from the store.
func TestOrderNeedsOnlyNameCityAndAddress(t *testing.T) {
	n := manualNegocio()
	n.Pedidos.CorreoGenerico = "pedidos@tienda.com"
	r := newRig(t, n)
	ctx := context.Background()
	const phone = "573001112233"
	if _, err := r.st.EnsureContact(ctx, phone, "Ana", true); err != nil {
		t.Fatal(err)
	}
	p := r.sv.Catalog.Default()
	res, err := r.sv.UpsertDraft(ctx, phone, sales.DraftInput{
		ProductSKU: p.SKU, OfferID: "2x", Name: "Ana", City: "medellin", Address: "Calle 10 # 20-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missing) != 0 || len(res.Warnings) != 0 || !res.ReadyToConfirm {
		t.Fatalf("faltan %v, advertencias %v", res.Missing, res.Warnings)
	}
	o, err := r.st.OpenOrderFor(ctx, phone)
	if err != nil {
		t.Fatal(err)
	}
	if o.Department != "Antioquia" || o.City != "Medellín" || o.Email != "pedidos@tienda.com" || o.CustomerPhone != "3001112233" {
		t.Fatalf("pedido: %+v", o)
	}
	if strings.Contains(res.Summary, "Correo") || strings.Contains(res.Summary, "barrio") {
		t.Fatalf("el resumen muestra datos internos: %s", res.Summary)
	}
}

// A city name shared by several departments is the only case where the
// department has to be asked again.
func TestAmbiguousCityAsksForTheDepartment(t *testing.T) {
	n := manualNegocio()
	n.Pedidos.CorreoGenerico = "pedidos@tienda.com"
	r := newRig(t, n)
	ctx := context.Background()
	const phone = "573001112244"
	if _, err := r.st.EnsureContact(ctx, phone, "Ana", true); err != nil {
		t.Fatal(err)
	}
	p := r.sv.Catalog.Default()
	res, err := r.sv.UpsertDraft(ctx, phone, sales.DraftInput{
		ProductSKU: p.SKU, OfferID: "2x", Name: "Ana", City: "La Unión", Address: "Calle 10 # 20-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ReadyToConfirm || !strings.Contains(strings.Join(res.Missing, ", "), "departamento") {
		t.Fatalf("debía pedir el departamento: faltan %v, advertencias %v", res.Missing, res.Warnings)
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), "departamento") {
		t.Fatalf("sin advertencia de ambigüedad: %v", res.Warnings)
	}
}

// Without a generic email configured the order still needs one, so an
// unconfigured store never sends an order to Dropi without client_email.
func TestEmailStillRequiredWithoutGenericOne(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	const phone = "573001112255"
	if _, err := r.st.EnsureContact(ctx, phone, "Ana", true); err != nil {
		t.Fatal(err)
	}
	p := r.sv.Catalog.Default()
	res, err := r.sv.UpsertDraft(ctx, phone, sales.DraftInput{
		ProductSKU: p.SKU, OfferID: "2x", Name: "Ana", City: "Medellín", Address: "Calle 10 # 20-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Missing, ", "), "correo") {
		t.Fatalf("sin correo genérico debe pedirlo: %v", res.Missing)
	}
}