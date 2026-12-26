package config

import (
	"strings"
	"testing"
)

func TestPedidosAskListAndPreview(t *testing.T) {
	p := PedidosConf{CorreoGenerico: "pedidos@tienda.com"}
	items := p.AskList("", "", "", "", "", "")
	if len(items) != 3 || items[0] != "Nombre" || items[1] != "Ciudad" || !strings.Contains(items[2], "Dirección") {
		t.Fatalf("lista: %v", items)
	}
	prev := p.Preview()
	if !strings.Contains(prev.Mensaje, "• Nombre") || !strings.Contains(prev.Mensaje, "• Ciudad") || prev.Aviso != "" {
		t.Fatalf("vista previa: %+v", prev)
	}
	completa := strings.Join(prev.Completa, " | ")
	if !strings.Contains(completa, "correo: pedidos@tienda.com") || !strings.Contains(completa, "departamento: se deduce de la ciudad") {
		t.Fatalf("completa: %v", prev.Completa)
	}
	full := PedidosConf{NombreCompleto: true, Departamento: PedidoDepartamentoSiempre, Barrio: PedidoBarrioSiempre, PedirCorreo: true}
	prev = full.Preview()
	for _, want := range []string{"Nombre y apellido", "Departamento", "Barrio", "Correo electrónico"} {
		if !strings.Contains(prev.Mensaje, want) {
			t.Errorf("falta %q en la vista previa: %s", want, prev.Mensaje)
		}
	}
	if !strings.Contains(prev.Aviso, "pedirá el correo") {
		t.Errorf("aviso al pedir correo: %q", prev.Aviso)
	}
	if got := p.AskList("Ana", "Medellín", "Antioquia", "Calle 10 # 20-30", "", ""); len(got) != 0 {
		t.Fatalf("no debía pedir nada: %v", got)
	}
	if bad := (PedidosConf{CorreoGenerico: "malo"}).Preview(); !strings.Contains(bad.Aviso, "no parece válido") {
		t.Fatalf("aviso de correo inválido: %q", bad.Aviso)
	}
	if !ValidEmail("pedidos@tienda.com") || ValidEmail("x") {
		t.Fatal("ValidEmail")
	}
	q := PedidosConf{Formato: "otro", Barrio: "otro"}
	q.Normalize()
	if q.Formato != PedidoFormatoLista || q.Barrio != PedidoBarrioAuto {
		t.Fatalf("Normalize: %+v", q)
	}
}
