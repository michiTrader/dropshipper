package store

import "context"

const contextCutoff = `COALESCE((SELECT MAX(id) FROM messages WHERE phone = ? AND kind = 'context_reset'), 0)`
const conversationOrder = `created_at > COALESCE((SELECT MAX(created_at) FROM messages WHERE phone = ? AND kind = 'context_reset'), '')`

func (s *Store) ChatContextCutoff(ctx context.Context, phone string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT `+contextCutoff, phone).Scan(&id)
	return id, err
}

// PurgeResult reports what a full chat restart deleted.
type PurgeResult struct {
	Messages int64 `json:"mensajes"`
	Drafts   int64 `json:"borradores"`
	Alerts   int64 `json:"avisos"`
}

// PurgeChat restarts a conversation from zero: every message, the notes the
// AI kept about the customer, the chat discount, the alerts that are not tied
// to a real order and every order that never left (drafts).
//
// Orders the customer already confirmed, or that were approved, dispatched or
// delivered, stay: they are real sales and the AI must still be able to answer
// about them. The audit trail is kept too, so the restart is never silent.
func (s *Store) PurgeChat(ctx context.Context, phone string) (PurgeResult, error) {
	var out PurgeResult
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts WHERE phone = ?`, phone).Scan(&exists); err != nil {
		return out, err
	}
	if exists == 0 {
		return out, ErrNotFound
	}
	steps := []struct {
		q    string
		args []any
		dst  *int64
	}{
		{`DELETE FROM alerts WHERE phone = ? AND (order_id = 0 OR order_id IN (SELECT id FROM orders WHERE phone = ? AND status = ?))`, []any{phone, phone, OrderDraft}, &out.Alerts},
		{`DELETE FROM orders WHERE phone = ? AND status = ?`, []any{phone, OrderDraft}, &out.Drafts},
		{`DELETE FROM chat_discounts WHERE phone = ?`, []any{phone}, nil},
		{`DELETE FROM messages WHERE phone = ?`, []any{phone}, &out.Messages},
	}
	for _, st := range steps {
		res, err := tx.ExecContext(ctx, st.q, st.args...)
		if err != nil {
			return out, err
		}
		if st.dst != nil {
			if n, err := res.RowsAffected(); err == nil {
				*st.dst = n
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contacts SET notes = '', unread = 0, stage = 'nuevo' WHERE phone = ?`, phone); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	return out, nil
}

func (s *Store) ResetChatContext(ctx context.Context, phone string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO messages(phone,direction,sender,kind,created_at)
		SELECT phone,'out','sistema','context_reset',? FROM contacts WHERE phone = ?`, now(), phone)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return 0, err
		}
		return 0, ErrNotFound
	}
	return res.LastInsertId()
}
