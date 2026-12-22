package convo

import (
	"context"
	"fmt"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/store"
)

func (e *Engine) ResetChatContext(ctx context.Context, phone string) (int64, error) {
	reply := e.lockFor(phone)
	reply.Lock()
	defer reply.Unlock()
	gate := e.lockFor("\x00" + phone)
	gate.Lock()
	defer gate.Unlock()
	id, err := e.Store.ResetChatContext(ctx, phone)
	if err == nil {
		e.Store.Audit(ctx, phone, "dueno", "contexto_reiniciado", "Se inició un contexto nuevo conservando el historial")
		e.Events.Publish(Event{Type: "contexto_reiniciado", Phone: phone, ID: id})
	}
	return id, err
}

// RestartChat wipes the whole conversation so the AI starts from zero with
// the next message: no history, no remembered notes and no open draft.
func (e *Engine) RestartChat(ctx context.Context, phone string) (store.PurgeResult, error) {
	reply := e.lockFor(phone)
	reply.Lock()
	defer reply.Unlock()
	gate := e.lockFor("\x00" + phone)
	gate.Lock()
	defer gate.Unlock()
	res, err := e.Store.PurgeChat(ctx, phone)
	if err == nil {
		e.Store.Audit(ctx, phone, "dueno", "chat_reiniciado", fmt.Sprintf("Se reinició el chat: %d mensajes y %d borradores eliminados", res.Messages, res.Drafts))
		e.Events.Publish(Event{Type: "chat_reiniciado", Phone: phone})
	}
	return res, err
}

func (e *Engine) deliverAutomatic(ctx context.Context, c store.Contact, sender, text string, replyTo int64, handoff bool) error {
	gate := e.lockFor("\x00" + c.Phone)
	gate.Lock()
	defer gate.Unlock()
	if e.Manual() && !c.Simulated {
		return store.ErrDraftConflict
	}
	current, err := e.Store.GetContact(ctx, c.Phone)
	if err != nil {
		return err
	}
	if current.AIPaused && !handoff {
		return store.ErrDraftConflict
	}
	return e.deliver(ctx, c, sender, text, replyTo)
}

func (e *Engine) SendAssistedDraft(ctx context.Context, phone, id, body string) error {
	gate := e.lockFor("\x00" + phone)
	gate.Lock()
	defer gate.Unlock()
	c, err := e.Store.GetContact(ctx, phone)
	if err != nil {
		return err
	}
	if err := e.Store.ClaimAssistedDraft(ctx, phone, id, body); err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	e.Store.Audit(sendCtx, phone, "dueno", "borrador_laia_aprobado", id)
	err = e.deliver(sendCtx, c, store.SenderOwner, body, 0)
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finishCancel()
	finishErr := e.Store.FinishAssistedDraft(finishCtx, phone, id, err == nil)
	if err != nil {
		return err
	}
	return finishErr
}
