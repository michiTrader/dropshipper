package store

import (
	"context"
	"time"
)

type Followup struct {
	Phone              string
	ReplyID, InboundID int64
}

// Only a successful AI response to the latest customer turn is eligible.
const followupCandidates = `FROM contacts c
	JOIN messages m ON m.id = (SELECT max(id) FROM messages WHERE phone = c.phone)
	JOIN messages i ON i.id = (SELECT max(id) FROM messages WHERE phone = c.phone AND direction = 'in')
	WHERE c.ai_paused = 0 AND c.archived = 0 AND c.simulated = 0
	AND m.sender = 'ia' AND m.direction = 'out' AND m.kind = 'text' AND m.reply_to_id = i.id
	AND m.status IN ('enviado','sent','delivered','read') AND m.created_at <= ?
	AND i.status <> 'tardio' AND i.created_at >= ? AND i.created_at > ?
	AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.phone = c.phone AND o.status NOT IN ('borrador','cancelado','rechazado','devuelto','entregado'))`

func (s *Store) DueFollowups(ctx context.Context, due, since, limit time.Time) ([]Followup, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.phone,m.id,i.id `+followupCandidates+` ORDER BY m.id`, due.UTC(), since.UTC(), limit.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Followup
	for rows.Next() {
		var f Followup
		if err := rows.Scan(&f.Phone, &f.ReplyID, &f.InboundID); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// ClaimFollowup records the attempt before calling WhatsApp. This prevents
// duplicates on a restart or when delivery is uncertain.
func (s *Store) ClaimFollowup(ctx context.Context, f Followup, body string, at, due, since, limit time.Time) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO messages(phone,direction,sender,kind,body,status,created_at,reply_to_id)
		SELECT c.phone,'out','sistema','seguimiento',?,'pendiente_envio',?,i.id `+followupCandidates+` AND c.phone=? AND m.id=? AND i.id=?`,
		body, at.UTC(), due.UTC(), since.UTC(), limit.UTC(), f.Phone, f.ReplyID, f.InboundID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE contacts SET last_message_at=? WHERE phone=?`, at.UTC(), f.Phone); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
