package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SaveWhatsAppWebhook persists a verified notification before acknowledging it.
func (s *Store) SaveWhatsAppWebhook(ctx context.Context, body []byte) error {
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	_, err := s.db.ExecContext(ctx, `INSERT INTO whatsapp_inbox(digest, body) VALUES(?, ?) ON CONFLICT(digest) DO NOTHING`, digest, body)
	return err
}

func (s *Store) NextWhatsAppWebhook(ctx context.Context) (int64, []byte, error) {
	var id int64
	var body []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, body FROM whatsapp_inbox ORDER BY id LIMIT 1`).Scan(&id, &body)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return id, body, err
}

func (s *Store) FinishWhatsAppWebhook(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM whatsapp_inbox WHERE id = ?`, id)
	return err
}

// PendingReply identifies the latest inbound message that still needs a reply.
// Read receipts and the panel's unread counter are independent of replies.
type PendingReply struct {
	Phone     string
	ID        int64
	WAID      string
	CreatedAt time.Time
}

const successfulOutbound = `direction = 'out' AND status IN ('enviado', 'sent', 'delivered', 'read', 'simulado')
	AND (sender <> 'sistema' OR reply_to_id > 0)`

const pendingRepliesQuery = `SELECT c.phone, m.id, m.wa_id, c.last_inbound_at FROM contacts c
	JOIN messages m ON m.id = (
		SELECT max(id) FROM messages WHERE phone = c.phone AND direction = 'in' AND status <> 'tardio'
	)
	WHERE c.ai_paused = 0 AND m.id > COALESCE((SELECT MAX(id) FROM messages WHERE phone = c.phone AND kind = 'context_reset'), 0) AND m.id > COALESCE((
		SELECT max(CASE WHEN reply_to_id > 0 THEN reply_to_id ELSE id END)
		FROM messages WHERE phone = c.phone AND ((` + successfulOutbound + `)
			OR (direction = 'out' AND kind IN ('video', 'image') AND status = 'failed' AND wa_id <> '' AND reply_to_id > 0))
	), 0)`

func (s *Store) PendingReply(ctx context.Context, phone string) (PendingReply, error) {
	var p PendingReply
	err := s.db.QueryRowContext(ctx, pendingRepliesQuery+` AND c.phone = ?`, phone).Scan(&p.Phone, &p.ID, &p.WAID, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return p, err
}

func (s *Store) PendingWhatsAppReplies(ctx context.Context) ([]PendingReply, error) {
	rows, err := s.db.QueryContext(ctx, pendingRepliesQuery+` AND c.simulated = 0 AND c.archived = 0 ORDER BY m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []PendingReply
	for rows.Next() {
		var p PendingReply
		if err := rows.Scan(&p.Phone, &p.ID, &p.WAID, &p.CreatedAt); err != nil {
			return nil, err
		}
		pending = append(pending, p)
	}
	return pending, rows.Err()
}

// LatestAnswerAt returns the point in the conversation covered by the last
// successful reply. A message written while that reply was being sent can
// still need an answer, even if WhatsApp delivers it later.
func (s *Store) LatestAnswerAt(ctx context.Context, phone string) (time.Time, error) {
	var at time.Time
	var repliedTo int64
	err := s.db.QueryRowContext(ctx, `SELECT created_at, reply_to_id FROM messages WHERE phone = ? AND `+successfulOutbound+` ORDER BY id DESC LIMIT 1`, phone).Scan(&at, &repliedTo)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil || repliedTo == 0 {
		return at, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT created_at FROM messages WHERE phone = ? AND id <= ? AND direction = 'in' AND status <> 'tardio'
		ORDER BY created_at DESC LIMIT 1`, phone, repliedTo).Scan(&at)
	return at, err
}
