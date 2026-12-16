package convo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

type testWhatsApp struct {
	sent int
	read string
	err  error
}

func TestFailedVideoReceiptDoesNotReplayCustomerTurn(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := t.Context()
	const phone = "573001112233"
	if _, err := r.st.EnsureContact(ctx, phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	in, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "Video"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirOut, Sender: store.SenderAI, Kind: "video", ReplyToID: in.ID, WAID: "accepted-video", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.PendingReply(ctx, phone); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("el video rechazado se reintentaría: %v", err)
	}
	next, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "Otro mensaje"})
	if err != nil {
		t.Fatal(err)
	}
	if reply, err := r.st.PendingReply(ctx, phone); err != nil || reply.ID != next.ID {
		t.Fatalf("nuevo turno: %+v %v", reply, err)
	}
}

func (w *testWhatsApp) SendText(context.Context, string, string) (string, error) {
	if w.err != nil {
		return "", w.err
	}
	w.sent++
	return fmt.Sprintf("out-%d", w.sent), nil
}

func (w *testWhatsApp) MarkRead(_ context.Context, waID string, _ bool) error {
	w.read = waID
	return nil
}

func TestPendingReplySurvivesRestartAndFailedSend(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	phone := "573001112233"
	r.eng.Debounce = time.Hour
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "¿Tienen la pizarra?", WAID: "in-1", At: time.Now().Add(-8 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.MarkRead(ctx, phone); err != nil {
		t.Fatal(err)
	}
	r.eng.Close() // shutdown before the original reply timer fires

	wa := &testWhatsApp{err: errors.New("conexión interrumpida")}
	engine := NewEngine(r.st, r.eng.Agent, r.sv, wa, r.eng.Negocio, r.eng.Log)
	engine.BubblePause = -1
	engine.ReplyWindow = func() time.Duration { return 24 * time.Hour }
	engine.Debounce = time.Hour
	defer engine.Close()
	engine.resumePendingReplies(ctx)
	if len(engine.timers) != 1 {
		t.Fatal("no se programó el mensaje guardado antes del apagado")
	}

	r.llm.push(text("Primer intento"), text("Sí, tenemos la pizarra disponible"))
	engine.Reply(ctx, phone)
	if wa.read != "" {
		t.Fatal("se marcó leído antes de responder")
	}
	wa.err = nil
	engine.Reply(ctx, phone)
	engine.Reply(ctx, phone) // repeated recovery must not send again
	if wa.sent != 1 || wa.read != "in-1" || len(r.llm.seen) != 2 {
		t.Fatalf("enviados=%d leído=%q llamadas=%d", wa.sent, wa.read, len(r.llm.seen))
	}
	for _, m := range r.llm.seen[1].Messages {
		if strings.Contains(m.Content, "Primer intento") {
			t.Fatal("la IA vio una respuesta que WhatsApp nunca recibió")
		}
	}
}

func TestPendingReplyKeepsNewMessageAndRespectsPauseAndWindow(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	phone := "573001112233"
	wa := &testWhatsApp{}
	r.eng.WA = wa
	r.eng.Debounce = time.Hour
	r.eng.ReplyWindow = func() time.Duration { return 24 * time.Hour }
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "Precio?", WAID: "in-1", At: time.Now().Add(-25 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	if wa.sent != 0 {
		t.Fatal("se envió fuera de la ventana de WhatsApp Cloud")
	}
	first, err := r.st.PendingReply(ctx, phone)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "¿Incluye envío?", WAID: "in-2", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	contact, err := r.st.GetContact(ctx, phone)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.eng.deliver(ctx, contact, store.SenderAI, "El precio es 89.900", first.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.SetPaused(ctx, phone, true); err != nil {
		t.Fatal(err)
	}
	r.eng.resumePendingReplies(ctx)
	r.eng.Reply(ctx, phone)
	if wa.sent != 1 || len(r.eng.timers) != 0 {
		t.Fatal("el chat en manos del dueño volvió a programarse")
	}
	if err := r.eng.SetPaused(ctx, phone, false); err != nil {
		t.Fatal(err)
	}
	r.eng.Reply(ctx, phone)
	if wa.sent != 2 || wa.read != "in-2" {
		t.Fatal("el mensaje que llegó durante el envío anterior se quedó sin respuesta")
	}
}
