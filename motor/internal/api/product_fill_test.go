package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/catalog"
)

func TestCreatingCandidateSheetImportsDropiDescription(t *testing.T) {
	fakeDropi(t, "tok-dropi-123456")
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-123456")
	candidate := e.do("POST", "/api/candidatos", map[string]any{
		"nombre": "Pizarra de prueba", "dropi_product_id": "556", "costo": 22500, "precio_venta": 89900,
	})
	if candidate.Code != http.StatusOK {
		t.Fatalf("guardar candidato: %s", candidate.Body)
	}
	res := e.do("POST", "/api/candidatos/1/crear-producto", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("crear ficha: %s", res.Body)
	}
	p, ok := e.cat.Get(res.json(t)["sku"].(string))
	if !ok || p.DropiDetails != "Medidas: 30 × 20 cm." || !strings.Contains(p.Short, "30 × 20 cm") || p.Offers[0].Price != 89900 {
		t.Fatalf("ficha creada: %+v", p)
	}
}

func TestProductFillKeepsManualFieldsAndRejectsInventedFacts(t *testing.T) {
	p := catalog.Product{Short: "Editado por la tienda", Precautions: []string{"Cuidado indicado por la tienda"}}
	applyProductFacts(&p, "Incluye una base. Limpia con un paño húmedo.", productFacts{
		Short: "Incluye una base.", Usage: "Limpia con un paño húmedo.", Ingredients: []string{"Incluye una base.", "Incluye cable USB."},
		Precautions: []string{"Limpia con un paño húmedo."},
	})
	if p.Short != "Editado por la tienda" || p.Usage != "Limpia con un paño húmedo." || len(p.Ingredients) != 1 || p.Ingredients[0] != "Incluye una base." || p.Precautions[0] != "Cuidado indicado por la tienda" {
		t.Fatalf("ficha completada: %+v", p)
	}
}

func TestProductFillExplainsRejectedDropiAccessAndAcceptsPastedDetails(t *testing.T) {
	fakeDropi(t, "tok-dropi-123456")
	e := newEnv(t, "")
	connectDropi(t, e, "tok-dropi-rechazado")
	path := "/api/productos/completar-ficha"
	body := map[string]any{"dropi_product_id": "556"}
	res := e.do("POST", path, body)
	if res.Code != http.StatusOK || !strings.Contains(res.Body, "Dropi rechazó el acceso al detalle") {
		t.Fatalf("aviso de acceso: %d %s", res.Code, res.Body)
	}
	body["ficha_proveedor_dropi"] = "Incluye un soporte y dos marcadores."
	res = e.do("POST", path, body)
	if res.Code != http.StatusOK || res.json(t)["aviso"] != "" || !strings.Contains(res.Body, `"descripcion_corta":"Incluye un soporte`) {
		t.Fatalf("ficha pegada: %d %s", res.Code, res.Body)
	}
}
