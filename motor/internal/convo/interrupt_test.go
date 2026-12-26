package convo

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/agent"
	"github.com/michiTrader/dropshipper/motor/internal/store"
)

// blockingResponder holds the first answer until its context is cancelled (or
// the test releases it), imitating a slow model. Later calls go to the real
// agent.
type blockingResponder struct {
	inner   Responder
	started chan int64
	release chan struct{}
	calls   atomic.Int32
}

func (b *blockingResponder) RespondThrough(ctx context.Context, phone string, throughID int64) (agent.Reply, error) {
	if b.calls.Add(1) == 1 {
		select {
		case b.started <- throughID:
		default:
		}
		select {
		case <-ctx.Done():
			return agent.Reply{}, ctx.Err()
		case <-b.release:
			return b.inner.RespondThrough(ctx, phone, throughID)
		}
	}
	return b.inner.RespondThrough(ctx, phone, throughID)
}

// A message that arrives while the AI is still preparing the previous answer
// cancels that work and both messages are answered together.
func TestNewMessageCancelsGenerationAndAnswersAll(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = 40 * time.Millisecond
	ctx := t.Context()
	const phone = "sim-interrumpe"
	gate := &blockingResponder{inner: r.eng.Agent, started: make(chan int64, 1), release: make(chan struct{})}
	r.eng.Agent = gate
	defer close(gate.release)
	r.llm.push(text("Claro, con gusto te ayudo."))

	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "i1", Text: "Hola, info de las gomitas", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.started:
	case <-time.After(3 * time.Second):
		t.Fatal("la IA no empezó a responder el primer mensaje")
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "i2", Text: "y lo pueden enviar hoy", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r, phone, 1)
	out := lastOut(t, r.st, phone)
	if len(out) != 1 || !strings.Contains(out[0].Body, "Claro, con gusto te ayudo.") {
		t.Fatalf("respuesta: %+v", out)
	}
	if len(r.llm.seen) != 1 {
		t.Fatalf("el trabajo cancelado no debía terminar en otra respuesta; llamadas al modelo: %d", len(r.llm.seen))
	}
	joined := ""
	for _, m := range r.llm.seen[0].Messages {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "info de las gomitas") || !strings.Contains(joined, "enviar hoy") {
		t.Fatalf("la respuesta no incluyó los dos mensajes:\n%s", joined)
	}
	if alerts, _ := r.st.OpenAlerts(ctx); len(alerts) != 0 {
		t.Fatalf("cancelar no debía generar alertas: %+v", alerts)
	}
	if sawAudit(t, r, phone, "error_ia") {
		t.Fatal("cancelar no debía registrarse como error de IA")
	}
	if _, err := r.st.PendingReply(ctx, phone); err == nil {
		t.Fatal("quedó un mensaje sin responder")
	}
}

// obligationResponder fails with context.Canceled after a committed tool, like
// confirmar_pedido does when the model is interrupted while writing its text.
type obligationResponder struct {
	started chan struct{}
	calls   atomic.Int32
}

func (o *obligationResponder) RespondThrough(ctx context.Context, phone string, throughID int64) (agent.Reply, error) {
	if o.calls.Add(1) == 1 {
		select {
		case o.started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return agent.Reply{
			ToolCalls: []string{"confirmar_pedido"},
			After:     []string{"Para pagar el anticipo de $45.000 usa @lullabites"},
		}, ctx.Err()
	}
	return agent.Reply{Bubbles: []string{"Respuesta a los mensajes nuevos."}}, nil
}

func TestCancelledGenerationStillDeliversPaymentInstructions(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = 40 * time.Millisecond
	ctx := t.Context()
	const phone = "sim-interrumpe-pago"
	fake := &obligationResponder{started: make(chan struct{}, 1)}
	r.eng.Agent = fake
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "p1", Text: "sí confirmo", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fake.started:
	case <-time.After(3 * time.Second):
		t.Fatal("la IA no empezó a responder la confirmación")
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "p2", Text: "¿hola?", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r, phone, 2)
	out := lastOut(t, r.st, phone)
	if len(out) != 2 || out[0].Sender != store.SenderSystem || !strings.Contains(out[0].Body, "$45.000") {
		t.Fatalf("debían salir las instrucciones de pago y la respuesta nueva: %+v", out)
	}
	if out[1].Sender != store.SenderAI || out[1].Body != "Respuesta a los mensajes nuevos." {
		t.Fatalf("respuesta nueva: %+v", out)
	}
	if alerts, _ := r.st.OpenAlerts(ctx); len(alerts) != 0 {
		t.Fatalf("no debía alertarse por la cancelación: %+v", alerts)
	}
	if sawAudit(t, r, phone, "error_ia") {
		t.Fatal("cancelar no debía registrarse como error de IA")
	}
}

// While the customer keeps writing, the wait restarts from the last message so
// the AI does not answer the first fragment on its own.
func TestDebounceWaitsUntilCustomerStopsSending(t *testing.T) {
	r := newRig(t, manualNegocio())
	r.eng.Debounce = 600 * time.Millisecond
	r.eng.BubblePause = -1
	ctx := t.Context()
	const phone = "sim-escribe"
	r.llm.push(text("Perfecto, ya te respondo."))
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "d1", Text: "Hola, info de las gomitas", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, WAID: "d2", Text: "y lo pueden enviar hoy", Simulated: true}); err != nil {
		t.Fatal(err)
	}
	// Past the first message's original deadline but before the new one.
	time.Sleep(500 * time.Millisecond)
	if got := len(r.llm.seen); got != 0 {
		t.Fatalf("la IA respondió antes de que el cliente terminara de escribir (llamadas: %d)", got)
	}
	waitIdle(t, r, phone, 1)
	if got := len(r.llm.seen); got != 1 {
		t.Fatalf("debía hacerse una sola llamada al modelo: %d", got)
	}
	joined := ""
	for _, m := range r.llm.seen[0].Messages {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "info de las gomitas") || !strings.Contains(joined, "enviar hoy") {
		t.Fatalf("la respuesta no incluyó los dos mensajes:\n%s", joined)
	}
}
