package store

import "context"

const contextCutoff = `COALESCE((SELECT MAX(id) FROM messages WHERE phone = ? AND kind = 'context_reset'), 0)`
const conversationOrder = `created_at > COALESCE((SELECT MAX(created_at) FROM messages WHERE phone = ? AND kind = 'context_reset'), '')`

func (s *Store) ChatContextCutoff(ctx context.Context, phone string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT `+contextCutoff, phone).Scan(&id)
	return id, err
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
