package convo

import (
	"context"
	"testing"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// A clear acceptance in the customer's own words (not in any fixed list) is
// enough: the model understands it and the engine lets the order through.
func TestNaturalAcceptanceOpensTheOrder(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	const phone = "sim-natural"
	r.llm.push(
		call("c1", "guardar_datos_pedido", map[string]string{"oferta_id": "2x", "nombre_completo": "Ana Gómez", "ciudad": "Medellín", "direccion": "Cra 76 # 33-20"}),
		text("Perfecto, Ana. Este es tu resumen."),
	)
	r.say(t, phone, "listo, mándelo pues")
	o, err := r.st.OpenOrderFor(ctx, phone)
	if err != nil || o.Status != store.OrderDraft || o.CustomerName != "Ana Gómez" {
		t.Fatalf("pedido: %+v %v", o, err)
	}
	if sawAudit(t, r, phone, "pedido_prematuro_bloqueado") {
		t.Fatal("se bloqueó una aceptación natural")
	}
}
