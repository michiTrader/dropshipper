package convo

import (
	"github.com/michiTrader/dropshipper/motor/internal/store"
	"testing"
	"time"
)

func TestManualPilotKeepsRealChatsAndRequiresOwnerSend(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := t.Context()
	wa := &testWhatsApp{}
	r.eng.WA = wa
	r.eng.ManualOnly = true
	r.eng.Debounce = time.Hour
	const phone = "fixture-manual"
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "Hola", WAID: "manual-1"}); err != nil {
		t.Fatal(err)
	}
	if len(r.eng.timers) != 0 {
		t.Fatal("real chat scheduled automatically")
	}
	r.eng.resumePendingReplies(ctx)
	r.eng.Reply(ctx, phone)
	r.eng.runFollowups(ctx)
	if err := r.eng.NotifyCustomer(ctx, phone, "automatic"); err != nil {
		t.Fatal(err)
	}
	r.eng.NotifyOwner(ctx, "automatic")
	if wa.sent != 0 || len(r.llm.seen) != 0 {
		t.Fatal("automatic delivery or AI call")
	}
	if _, err := r.st.PendingReply(ctx, phone); err != nil {
		t.Fatal("pending message lost", err)
	}
	if err := r.eng.SetPaused(ctx, phone, false); err == nil {
		t.Fatal("unpause bypass")
	}
	if err := r.eng.SetPaused(ctx, phone, true); err != nil {
		t.Fatal(err)
	}
	rev, err := r.st.ChatRevision(ctx, phone)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.st.SaveAssistedDraft(ctx, phone, "Respuesta revisada", rev)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.eng.SendAssistedDraft(ctx, phone, d.ID, d.Body); err != nil {
		t.Fatal(err)
	}
	if wa.sent != 1 {
		t.Fatal("manual draft not sent", wa.sent)
	}
	messages, err := r.st.Messages(ctx, phone, 0, 10)
	if err != nil || len(messages) != 2 || messages[1].Sender != store.SenderOwner {
		t.Fatal("conversation not preserved", err)
	}
}
