package config

import (
	"strings"
	"testing"
)

func TestPedidosDefaults(t *testing.T) {
	n := DefaultNegocio()
	if n.Pedidos.Formato != PedidoFormatoLista || n.Pedidos.Departamento != PedidoDepartamentoAuto || n.Pedidos.Barrio != PedidoBarrioAuto || n.Pedidos.NombreCompleto || n.Pedidos.PedirCorreo {
		t.Fatalf("defaults: %+v", n.Pedidos)
	}
	var empty Negocio
	empty.Pedidos = PedidosConf{Formato: "otro", Departamento: "otro", Barrio: "otro"}
	empty.ApplyDefaults()
	if empty.Pedidos.Formato != PedidoFormatoLista || empty.Pedidos.Departamento != PedidoDepartamentoAuto || empty.Pedidos.Barrio != PedidoBarrioAuto {
		t.Fatalf("valores desconocidos deben caer al comportamiento de siempre: %+v", empty.Pedidos)
	}
}

func TestPideCorreo(t *testing.T) {
	if !(PedidosConf{}).PideCorreo() {
		t.Fatal("sin correo genérico hay que pedirlo")
	}
	if (PedidosConf{CorreoGenerico: "pedidos@tienda.com"}).PideCorreo() {
		t.Fatal("con correo genérico no se pide")
	}
	if !(PedidosConf{CorreoGenerico: "pedidos@tienda.com", PedirCorreo: true}).PideCorreo() {
		t.Fatal("el dueño puede pedirlo igual")
	}
}

func TestPedidosPromptFollowsPolicy(t *testing.T) {
	p := PedidosConf{CorreoGenerico: "pedidos@tienda.com"}
	prompt := p.Prompt()
	for _, want := range []string{"NO pidas la cédula", "correo genérico", "lista corta con viñetas", "no hace falta el apellido"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("falta %q en el prompt", want)
		}
	}
	steps := PedidosConf{CorreoGenerico: "pedidos@tienda.com", NombreCompleto: true, Departamento: PedidoDepartamentoSiempre, Barrio: PedidoBarrioSiempre, Formato: PedidoFormatoPasos}
	prompt = steps.Prompt()
	for _, want := range []string{"de a uno o dos por mensaje", "nombre y apellido", "Pregunta también el departamento", "Pregunta también el barrio"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("falta %q en el prompt por pasos", want)
		}
	}
	ask := PedidosConf{PedirCorreo: true}.AskInstruction([]string{"correo electrónico"})
	if !strings.Contains(ask, "correo electrónico") || strings.Contains(ask, "cédula") {
		t.Fatalf("instrucción: %s", ask)
	}
	inst := p.AskInstruction([]string{"ciudad"})
	if !strings.Contains(inst, "lista corta") || !strings.Contains(inst, "ni correo electrónico") {
		t.Fatalf("instrucción por defecto: %s", inst)
	}
	if ready := steps.ReadyPrompt(); !strings.Contains(ready, "de a uno o dos por mensaje") {
		t.Fatalf("ready: %s", ready)
	}
}
