package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

func (r *Registry) ReplyDraft(ctx context.Context, userID, workspaceID, conversationID string, text *string, clear bool) (string, error) {
	if text != nil && (!utf8.ValidString(*text) || utf8.RuneCountInString(*text) > 4000 || strings.ContainsRune(*text, 0)) {
		return "", ErrOperationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, text != nil || clear); err != nil {
		return "", err
	}
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM saas_conversations WHERE workspace_id=? AND id=?`, workspaceID, conversationID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	var out string
	switch {
	case clear:
		_, err = tx.ExecContext(ctx, `DELETE FROM saas_reply_drafts WHERE workspace_id=? AND conversation_id=?`, workspaceID, conversationID)
	case text != nil:
		out = *text
		_, err = tx.ExecContext(ctx, `INSERT INTO saas_reply_drafts(workspace_id,conversation_id,body) VALUES(?,?,?) ON CONFLICT(workspace_id,conversation_id) DO UPDATE SET body=excluded.body`, workspaceID, conversationID, out)
	default:
		err = tx.QueryRowContext(ctx, `SELECT body FROM saas_reply_drafts WHERE workspace_id=? AND conversation_id=?`, workspaceID, conversationID).Scan(&out)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	}
	if err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return out, nil
}
