package convo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func TestAssistedDraftRejectsStaleApprovalAndSendsEditedTextOnce(t *testing.T) {
	r := newRig(t, manualNegocio())
	ctx := context.Background()
	phone := "sim-draft"
	r.eng.Debounce = time.Hour
	receive := func(text string) {
		t.Helper()
		if err := r.eng.HandleInbound(ctx, Inbound{Phone: phone, Text: text, Simulated: true}); err != nil {
			t.Fatal(err)
		}
	}
	receive("Hola, busco un regalo")
	if err := r.eng.SetPaused(ctx, phone, true); err != nil {
		t.Fatal(err)
	}
	draft := func() store.AssistedDraft {
		t.Helper()
		rev, err := r.st.ChatRevision(ctx, phone)
		if err != nil {
			t.Fatal(err)
		}
		d, err := r.st.SaveAssistedDraft(ctx, phone, "También tenemos otros productos", rev)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := draft()
	receive("Es para Navidad")
	if err := r.eng.SendAssistedDraft(ctx, phone, d.ID, d.Body); !errors.Is(err, store.ErrDraftConflict) {
		t.Fatalf("borrador anterior aceptado: %v", err)
	}
	d = draft()
	if err := r.eng.SendAssistedDraft(ctx, phone, d.ID, "Tengo otras opciones de regalo"); err != nil {
		t.Fatal(err)
	}
	if err := r.eng.SendAssistedDraft(ctx, phone, d.ID, d.Body); !errors.Is(err, store.ErrDraftConflict) {
		t.Fatalf("envío duplicado: %v", err)
	}
	rows, err := r.st.Messages(ctx, phone, 0, 10)
	if err != nil || len(rows) != 3 || rows[2].Body != "Tengo otras opciones de regalo" || rows[2].Sender != store.SenderOwner {
		t.Fatalf("mensajes: %v (%v)", rows, err)
	}
}
