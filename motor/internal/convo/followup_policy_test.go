package convo

import (
	"strings"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func followupRig(t *testing.T, setup func(*int, *int, *string)) (*rig, *testWhatsApp, string) {
	t.Helper()
	n := manualNegocio()
	now := time.Now().UTC()
	n.Conversacion.SeguimientoActivo = true
	n.Conversacion.SeguimientoMinutos = 120
	n.Conversacion.SeguimientoDesde = now.Add(-8 * time.Hour)
	if setup != nil {
		setup(&n.Conversacion.SeguimientoHoraInicio, &n.Conversacion.SeguimientoHoraFin, &n.Conversacion.SeguimientoTexto)
	}
	r := newRig(t, n)
	wa := &testWhatsApp{}
	r.eng.WA = wa
	ctx := t.Context()
	const phone = "573001119999"
	if _, err := r.st.EnsureContact(ctx, phone, "Cliente", false); err != nil {
		t.Fatal(err)
	}
	in, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirIn, Sender: store.SenderCustomer, Body: "¿Cuánto cuesta?", CreatedAt: now.Add(-3*time.Hour - time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.AddMessage(ctx, store.Message{Phone: phone, Direction: store.DirOut, Sender: store.SenderAI, Status: "enviado", ReplyToID: in.ID, CreatedAt: now.Add(-3 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return r, wa, phone
}

func TestFollowupRespectsHoursAndText(t *testing.T) {
	h := time.Now().In(time.FixedZone("COT", -5*3600)).Hour()
	start, end := (h+2)%24, (h+4)%24
	r, wa, _ := followupRig(t, func(ini, fin *int, _ *string) { *ini, *fin = start, end })
	r.eng.runFollowups(t.Context())
	if wa.sent != 0 {
		t.Fatalf("fuera de horario envió %d recordatorios", wa.sent)
	}
	r2, wa2, phone2 := followupRig(t, func(ini, fin *int, text *string) {
		*ini, *fin = h, (h+2)%24
		*text = "¿Te ayudo a completar tu pedido?"
	})
	r2.eng.runFollowups(t.Context())
	if wa2.sent != 1 {
		t.Fatalf("en horario debía enviar uno, envió %d", wa2.sent)
	}
	ms, err := r2.st.Messages(t.Context(), phone2, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range ms {
		if m.Kind == "seguimiento" && strings.Contains(m.Body, "¿Te ayudo a completar tu pedido?") {
			found = true
		}
	}
	if !found {
		t.Fatal("no se envió el texto propio del recordatorio")
	}
}
