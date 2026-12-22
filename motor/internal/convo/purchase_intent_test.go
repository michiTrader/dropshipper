package convo

import (
	"strings"
	"testing"
	"time"
)

func TestSellerDoesNotAskForDataBeforePurchase(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = time.Hour
	phone := "sim-no-datos-temprano"
	p := r.sv.Catalog.Default()
	r.llm.push(call("prematuro", "guardar_datos_pedido", fullDraft("ana@gmail.com")), text("Cuesta $89.900. ¿Me das tu correo, teléfono y dirección?"), text("Cuesta $89.900. ¿Te gustaría hacer el pedido?"))
	if err := r.eng.HandleInbound(t.Context(), Inbound{Phone: phone, Text: "¿Qué precio tiene " + p.Name + "?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(t.Context(), phone)
	orders, err := r.st.OrdersFor(t.Context(), phone)
	if err != nil || len(orders) != 0 {
		t.Fatalf("pedido prematuro: %+v %v", orders, err)
	}
	var answer string
	for _, m := range lastOut(t, r.st, phone) {
		answer += " " + m.Body
	}
	if !strings.Contains(answer, "$89.900") || !strings.Contains(answer, "pagas al recibir el producto") || strings.Contains(answer, "correo") || strings.Contains(answer, "dirección") {
		t.Fatalf("respuesta: %s", answer)
	}
	if !sawAudit(t, r, phone, "pedido_prematuro_bloqueado") {
		t.Fatal("no se bloqueó la herramienta")
	}
	if err := r.eng.HandleInbound(t.Context(), Inbound{Phone: phone, Text: "Sí, por favor", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(t.Context(), phone)
	answer = ""
	for _, m := range lastOut(t, r.st, phone) {
		answer += " " + m.Body
	}
	if !strings.Contains(answer, "Nombre") || !strings.Contains(answer, "Ciudad") || !strings.Contains(answer, "Dirección") || strings.Contains(answer, "correo") || strings.Contains(answer, "teléfono") {
		t.Fatalf("la compra aceptada debe empezar por el destino elegido: %s", answer)
	}
}
