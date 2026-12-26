package convo

import (
	"testing"
	"time"
)

// The owner chooses the reply mode in Ajustes: it applies at runtime, without
// restarting, and the server startup guard still wins over the panel.
func TestReplyModeFollowsBusinessSetting(t *testing.T) {
	n := manualNegocio()
	n.Conversacion.ModoManualAsistido = true
	r := newRig(t, n)
	ctx := t.Context()
	r.eng.WA = &testWhatsApp{}
	r.eng.Debounce = time.Hour
	const phone = "fixture-mode"
	if !r.eng.Manual() {
		t.Fatal("manual setting ignored")
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "Hola", WAID: "mode-1"}); err != nil {
		t.Fatal(err)
	}
	if len(r.eng.timers) != 0 {
		t.Fatal("real chat scheduled while the owner reviews every answer")
	}
	if err := r.eng.SetPaused(ctx, phone, false); err == nil {
		t.Fatal("unpause bypass in manual mode")
	}
	if got := r.eng.ResumeRealChats(ctx); got != 0 {
		t.Fatalf("nothing may be resumed in manual mode: %d", got)
	}

	// The owner switches to automatic replies from the panel.
	n.Conversacion.ModoManualAsistido = false
	r.eng.Negocio.Set(n)
	if r.eng.Manual() {
		t.Fatal("automatic setting ignored")
	}
	r.eng.resumePendingReplies(ctx)
	if len(r.eng.timers) == 0 {
		t.Fatal("pending message not resumed after switching to automatic")
	}

	// A chat the owner took stays paused until it is handed back.
	if err := r.eng.SetPaused(ctx, phone, true); err != nil {
		t.Fatal(err)
	}
	if got := r.eng.ResumeRealChats(ctx); got != 1 {
		t.Fatalf("paused chat not returned to the AI: %d", got)
	}
	c, err := r.st.GetContact(ctx, phone)
	if err != nil || c.AIPaused {
		t.Fatalf("chat still paused: %+v %v", c, err)
	}

	// The startup guard cannot be turned off from the panel.
	r.eng.ManualOnly = true
	if !r.eng.Manual() {
		t.Fatal("startup guard bypassed")
	}
	if got := r.eng.ResumeRealChats(ctx); got != 0 {
		t.Fatalf("startup guard resumed chats: %d", got)
	}
}

// Handing many chats back at once must not answer old conversations out of
// the blue: only the regular sweep resumes pending replies, inside the window.
func TestResumeRealChatsLeavesOldMessagesAlone(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := t.Context()
	r.eng.WA = &testWhatsApp{}
	r.eng.Debounce = time.Hour
	r.eng.ReplyWindow = func() time.Duration { return 24 * time.Hour }
	const phone = "573001112233"
	if _, err := r.st.EnsureContact(ctx, phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.SetPaused(ctx, phone, true); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: "Hola", WAID: "old-1", At: time.Now().Add(-72 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if len(r.eng.timers) != 0 {
		t.Fatal("a paused chat must not schedule an answer")
	}
	if got := r.eng.ResumeRealChats(ctx); got != 1 {
		t.Fatalf("paused chat not returned to the AI: %d", got)
	}
	if len(r.eng.timers) != 0 {
		t.Fatal("handing the chat back answered an old conversation")
	}
	r.eng.resumePendingReplies(ctx)
	if len(r.eng.timers) != 0 {
		t.Fatal("the reply window must skip a message older than 24 hours")
	}
	c, err := r.st.GetContact(ctx, phone)
	if err != nil || c.AIPaused {
		t.Fatalf("chat still paused: %+v %v", c, err)
	}
}
