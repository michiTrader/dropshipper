package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

const draftSchema = `CREATE TABLE IF NOT EXISTS assisted_drafts (
	phone TEXT PRIMARY KEY REFERENCES contacts(phone) ON DELETE CASCADE,
	id TEXT NOT NULL UNIQUE,
	body TEXT NOT NULL,
	last_message_id INTEGER NOT NULL,
	state TEXT NOT NULL DEFAULT 'borrador'
)`

var ErrDraftConflict = errors.New("el chat cambió o este borrador ya se procesó. Revisa la conversación")

type AssistedDraft struct {
	ID        string `json:"id"`
	Body      string `json:"texto"`
	MessageID int64  `json:"mensaje_id"`
	State     string `json:"estado"`
}

func (s *Store) ChatRevision(ctx context.Context, phone string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM messages WHERE phone=?`, phone).Scan(&id)
	return id, err
}

func (s *Store) AssistedDraft(ctx context.Context, phone string) (AssistedDraft, error) {
	var d AssistedDraft
	err := s.db.QueryRowContext(ctx, `SELECT id,body,last_message_id,state FROM assisted_drafts WHERE phone=?`, phone).Scan(&d.ID, &d.Body, &d.MessageID, &d.State)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

func (s *Store) SaveAssistedDraft(ctx context.Context, phone, body string, revision int64) (AssistedDraft, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return AssistedDraft{}, err
	}
	d := AssistedDraft{ID: hex.EncodeToString(token[:]), Body: body, MessageID: revision, State: "borrador"}
	res, err := s.db.ExecContext(ctx, `INSERT INTO assisted_drafts(phone,id,body,last_message_id,state)
		SELECT phone,?,?,?,'borrador' FROM contacts WHERE phone=? AND ai_paused=1
		AND ? = (SELECT COALESCE(MAX(id),0) FROM messages WHERE phone=?)
		ON CONFLICT(phone) DO UPDATE SET id=excluded.id,body=excluded.body,last_message_id=excluded.last_message_id,state='borrador'
		WHERE assisted_drafts.state<>'enviando'`, d.ID, body, revision, phone, revision, phone)
	return d, draftChanged(res, err)
}

func (s *Store) ClaimAssistedDraft(ctx context.Context, phone, id, body string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE assisted_drafts SET body=?,state='enviando'
		WHERE phone=? AND id=? AND state='borrador'
		AND EXISTS(SELECT 1 FROM contacts WHERE phone=? AND ai_paused=1)
		AND last_message_id=(SELECT COALESCE(MAX(id),0) FROM messages WHERE phone=?)`, body, phone, id, phone, phone)
	return draftChanged(res, err)
}

func (s *Store) FinishAssistedDraft(ctx context.Context, phone, id string, sent bool) error {
	state := "revisar"
	if sent {
		state = "enviado"
	}
	_, err := s.db.ExecContext(ctx, `UPDATE assisted_drafts SET state=? WHERE phone=? AND id=? AND state='enviando'`, state, phone, id)
	return err
}

func (s *Store) RecoverAssistedDrafts(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE assisted_drafts SET state='revisar' WHERE state='enviando'`)
	return err
}

func draftChanged(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrDraftConflict
	}
	return err
}
