package convo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/config"
	"github.com/michiTrader/dropshipper/motor/internal/sales"
)

func policyRig(t *testing.T, mutate func(*config.Negocio)) *rig {
	t.Helper()
	n := manualNegocio()
	n.Pedidos.CorreoGenerico = "pedidos@tienda.com"
	if mutate != nil {
		mutate(&n)
	}
	return newRig(t, n)
}

func draftFor(t *testing.T, r *rig, phone string, in sales.DraftInput) sales.DraftResult {
	t.Helper()
	if _, err := r.st.EnsureContact(context.Background(), phone, "Ana", true); err != nil {
		t.Fatal(err)
	}
	in.ProductSKU = r.sv.Catalog.Default().SKU
	if in.OfferID == "" {
		in.OfferID = "2x"
	}
	res, err := r.sv.UpsertDraft(context.Background(), phone, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPolicyNombreCompleto(t *testing.T) {
	r := policyRig(t, func(n *config.Negocio) { n.Pedidos.NombreCompleto = true })
	res := draftFor(t, r, "573001110001", sales.DraftInput{Name: "Ana", City: "Medellín", Address: "Calle 10 # 20-30"})
	if !strings.Contains(strings.Join(res.Warnings, " "), "nombre y apellido") {
		t.Fatalf("un solo nombre debía advertir: %v", res.Warnings)
	}
	empty := draftFor(t, r, "573001110002", sales.DraftInput{City: "Medellín", Address: "Calle 10 # 20-30"})
	if !strings.Contains(strings.Join(empty.Missing, ","), "nombre completo") {
		t.Fatalf("debía pedir nombre completo: %v", empty.Missing)
	}
}

func TestPolicyBarrioSiempre(t *testing.T) {
	r := policyRig(t, func(n *config.Negocio) { n.Pedidos.Barrio = config.PedidoBarrioSiempre })
	res := draftFor(t, r, "573001110003", sales.DraftInput{Name: "Ana", City: "Medellín", Address: "Calle 10 # 20-30"})
	if !strings.Contains(strings.Join(res.Missing, ","), "barrio") {
		t.Fatalf("debía pedir el barrio: %v", res.Missing)
	}
}

func TestPolicyDepartamentoSiempre(t *testing.T) {
	r := policyRig(t, func(n *config.Negocio) { n.Pedidos.Departamento = config.PedidoDepartamentoSiempre })
	phone := "573001110004"
	res := draftFor(t, r, phone, sales.DraftInput{Name: "Ana", City: "Medellín", Address: "Calle 10 # 20-30"})
	if !strings.Contains(strings.Join(res.Missing, ","), "departamento") || res.ReadyToConfirm {
		t.Fatalf("debía pedir el departamento: %v", res.Missing)
	}
	o, err := r.st.OpenOrderFor(context.Background(), phone)
	if err != nil || o.Department != "" {
		t.Fatalf("no debía deducir el departamento: %+v %v", o, err)
	}
}

func TestPolicyPedirCorreoSkipsGenericEmail(t *testing.T) {
	r := policyRig(t, func(n *config.Negocio) { n.Pedidos.PedirCorreo = true })
	phone := "573001110005"
	res := draftFor(t, r, phone, sales.DraftInput{Name: "Ana", City: "Medellín", Address: "Calle 10 # 20-30"})
	if !strings.Contains(strings.Join(res.Missing, ","), "correo electrónico") {
		t.Fatalf("debía pedir el correo: %v", res.Missing)
	}
	o, err := r.st.OpenOrderFor(context.Background(), phone)
	if err != nil || o.Email != "" {
		t.Fatalf("no debía escribir el correo genérico: %+v %v", o, err)
	}
}

func TestPolicyFormatoPasosAsksOneStepAtATime(t *testing.T) {
	r := policyRig(t, func(n *config.Negocio) { n.Pedidos.Formato = config.PedidoFormatoPasos })
	r.eng.Debounce = time.Hour
	ctx := context.Background()
	phone := "sim-pasos"
	p := r.sv.Catalog.Default()
	r.llm.push(text("Cuesta $89.900. ¿Te gustaría hacer el pedido?"))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "¿Qué precio tiene " + p.Name + "?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	r.llm.push(text("Listo"))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "Sí, por favor", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	var answer string
	for _, m := range lastOut(t, r.st, phone) {
		answer += " " + m.Body
	}
	if !strings.Contains(answer, "¿En qué dirección te gustaría recibir el pedido?") || strings.Contains(answer, "•") {
		t.Fatalf("por pasos debía preguntar solo la dirección: %s", answer)
	}
}

// The department is deduced from the city, so it is not asked before the city.
func TestMissingDoesNotAskDepartmentBeforeCity(t *testing.T) {
	r := policyRig(t, nil)
	res := draftFor(t, r, "573001110009", sales.DraftInput{Name: "Ana", Address: "Calle 10 # 20-30"})
	faltan := strings.Join(res.Missing, ",")
	if strings.Contains(faltan, "departamento") || !strings.Contains(faltan, "ciudad") {
		t.Fatalf("sin ciudad no debía pedir departamento: %v", res.Missing)
	}
	r2 := policyRig(t, func(n *config.Negocio) { n.Pedidos.Departamento = config.PedidoDepartamentoSiempre })
	res2 := draftFor(t, r2, "573001110010", sales.DraftInput{Name: "Ana", Address: "Calle 10 # 20-30"})
	faltan2 := strings.Join(res2.Missing, ",")
	if !strings.Contains(faltan2, "departamento") || !strings.Contains(faltan2, "ciudad") {
		t.Fatalf("con la política de pedir departamento debía listar ambos: %v", res2.Missing)
	}
}
