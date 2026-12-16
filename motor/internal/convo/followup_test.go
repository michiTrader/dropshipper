package convo

import (
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestFollowupOnlyOnceForEligibleChats(t *testing.T) {
	n := manualNegocio()
	now := time.Now().UTC()
	n.Conversacion.SeguimientoActivo = true
	n.Conversacion.SeguimientoMinutos = 120
	n.Conversacion.SeguimientoDesde = now.Add(-8 * time.Hour)
	r := newRig(t, n)
	wa := &testWhatsApp{}
	r.eng.WA = wa
	ctx := t.Context()
	for i, tc := range []struct {
		text            string
		age             time.Duration
		paused, replied bool
	}{
		{"¿Cuánto cuesta?", 3 * time.Hour, false, false},
		{"¿Cuánto cuesta?", time.Hour, false, false},
		{"No me interesa", 3 * time.Hour, false, false},
		{"¿Cuál es el precio?", 3 * time.Hour, true, false},
		{"¿Cuál es el precio?", 3 * time.Hour, false, true},
		{"¿Cuál es el precio?", 25 * time.Hour, false, false},
	} {
		phone := "57300000000" + string(rune('1'+i))
		if _, err := r.st.EnsureContact(ctx, phone, "Cliente", false); err != nil {
			t.Fatal(err)
		}
		add := func(m store.Message) store.Message {
			t.Helper()
			m.Phone = phone
			msg, err := r.st.AddMessage(ctx, m)
			if err != nil {
				t.Fatal(err)
			}
			return msg
		}
		in := add(store.Message{Direction: store.DirIn, Sender: store.SenderCustomer, Body: tc.text, CreatedAt: now.Add(-tc.age - time.Minute)})
		add(store.Message{Direction: store.DirOut, Sender: store.SenderAI, Status: "enviado", ReplyToID: in.ID, CreatedAt: now.Add(-tc.age)})
		if tc.paused {
			if err := r.st.SetAIPaused(ctx, phone, true); err != nil {
				t.Fatal(err)
			}
		}
		if tc.replied {
			add(store.Message{Direction: store.DirIn, Sender: store.SenderCustomer, Body: "Gracias", CreatedAt: now})
		}
	}
	r.eng.runFollowups(ctx)
	r.eng.runFollowups(ctx)
	if wa.sent != 1 {
		t.Fatalf("envíos: %d, se esperaba uno", wa.sent)
	}
}
