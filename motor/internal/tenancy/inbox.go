package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// InboundMessage is internal-only: the caller must authenticate the provider
// webhook before storing. The workspace is never accepted from the payload.
type InboundMessage struct {
	ProviderPhoneID   string
	ProviderMessageID string
	Sender            string
	Kind              string
	Text              string
	Timestamp         int64
}

type Conversation struct {
	ID             string `json:"id"`
	ConnectionID   string `json:"conexion_id"`
	Phone          string `json:"numero"`
	ConnectionName string `json:"nombre_conexion"`
	Sender         string `json:"remitente"`
	LastMessageAt  int64  `json:"ultimo_mensaje_en"`
	LastMessage    string `json:"ultimo_mensaje"`
}

type ConversationMessage struct {
	ID         string `json:"id"`
	Kind       string `json:"tipo"`
	Text       string `json:"texto"`
	SentAt     int64  `json:"enviado_en"`
	ReceivedAt int64  `json:"recibido_en"`
}

func validInboundMessage(in InboundMessage, now int64) bool {
	if !validCloudID(in.ProviderPhoneID) || len(in.ProviderMessageID) < 1 || len(in.ProviderMessageID) > 512 ||
		in.Timestamp <= 0 || in.Timestamp > now+300 {
		return false
	}
	for i := range len(in.ProviderMessageID) {
		if in.ProviderMessageID[i] < 0x21 || in.ProviderMessageID[i] > 0x7e {
			return false
		}
	}
	p := in.Sender
	if len(p) < 9 || len(p) > 16 || p[0] != '+' || p[1] < '1' || p[1] > '9' {
		return false
	}
	for i := 2; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return false
		}
	}
	switch in.Kind {
	case "unsupported":
		return in.Text == ""
	case "text":
		return len(in.Text) > 0 && len(in.Text) <= 16384 &&
			utf8.ValidString(in.Text) && utf8.RuneCountInString(in.Text) <= 4096 && !strings.ContainsRune(in.Text, 0)
	default:
		return false
	}
}

// StoreInboundMessage routes exclusively through an active verified Cloud
// identity, then persists atomically with provider deduplication. Duplicate
// messages return false,nil. So do events sent at or before this claim's
// initial verification second (ambiguous/pre-claim events are intentionally
// discarded to avoid importing a former owner's conversations). A refreshed
// token does not advance this boundary. Disabled/unknown identities return
// ErrNotFound. No messages are sent and no assistants are invoked.
func (r *Registry) StoreInboundMessage(ctx context.Context, in InboundMessage) (bool, error) {
	now := time.Now().Unix()
	if !validInboundMessage(in, now) {
		return false, ErrOperationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var workspaceID, connectionID string
	var claimedAt int64
	err = tx.QueryRowContext(ctx, `SELECT v.workspace_id,v.connection_id,e.claimed_at
		FROM saas_whatsapp_cloud_credentials v
		JOIN saas_whatsapp_connections c ON c.workspace_id=v.workspace_id AND c.id=v.connection_id
		JOIN saas_whatsapp_cloud_route_epochs e ON e.workspace_id=v.workspace_id AND e.connection_id=v.connection_id
		WHERE v.provider_phone_id=? AND c.status='pending' AND c.channel='cloud_api' AND c.phone=v.verified_phone`,
		in.ProviderPhoneID).Scan(&workspaceID, &connectionID, &claimedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if in.Timestamp <= claimedAt {
		return false, nil
	}
	// The digest-only receipt has no tenant foreign key; it blocks replays
	// even after a workspace's historical messages are legitimately deleted.
	receipt := digest(in.ProviderPhoneID + ":" + in.ProviderMessageID)
	res, err := tx.ExecContext(ctx, `INSERT INTO saas_inbound_message_receipts(receipt_hash)
		VALUES(?) ON CONFLICT(receipt_hash) DO NOTHING`, receipt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	conversationID, err := randomSecret()
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO saas_conversations(workspace_id,id,connection_id,sender,last_message_at)
		VALUES(?,?,?,?,?) ON CONFLICT(workspace_id,connection_id,sender) DO NOTHING`, workspaceID, conversationID, connectionID, in.Sender, in.Timestamp); err != nil {
		return false, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT id FROM saas_conversations
		WHERE workspace_id=? AND connection_id=? AND sender=?`, workspaceID, connectionID, in.Sender).Scan(&conversationID); err != nil {
		return false, err
	}
	messageID, err := randomSecret()
	if err != nil {
		return false, err
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO saas_conversation_messages
		(workspace_id,conversation_id,id,provider_phone_id,provider_message_id,kind,body,sent_at,received_at)
		VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(provider_phone_id,provider_message_id) DO NOTHING`,
		workspaceID, conversationID, messageID, in.ProviderPhoneID, in.ProviderMessageID, in.Kind, in.Text, in.Timestamp, now)
	if err != nil {
		return false, err
	}
	n, err = res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil // rollback possible new empty conversation
	}
	if _, err = tx.ExecContext(ctx, `UPDATE saas_conversations SET last_message_at=max(last_message_at,?)
		WHERE workspace_id=? AND id=?`, in.Timestamp, workspaceID, conversationID); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ListConversations requires membership and returns one entry per connection
// and canonical sender, ordered by newest sent message time.
func (r *Registry) ListConversations(ctx context.Context, userID, workspaceID string, limit, offset int) ([]Conversation, error) {
	if !validPage(limit, offset) {
		return nil, ErrOperationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT v.id,c.id,c.phone,c.name,v.sender,v.last_message_at,
		coalesce((SELECT CASE WHEN m.kind='unsupported' THEN '[Mensaje no compatible]' ELSE substr(m.body,1,512) END
			FROM saas_conversation_messages m WHERE m.workspace_id=v.workspace_id AND m.conversation_id=v.id
			ORDER BY m.sent_at DESC,m.seq DESC LIMIT 1),'')
		FROM saas_conversations v JOIN saas_whatsapp_connections c ON c.workspace_id=v.workspace_id AND c.id=v.connection_id
		WHERE v.workspace_id=? ORDER BY v.last_message_at DESC,v.id LIMIT ? OFFSET ?`,
		workspaceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ID, &c.ConnectionID, &c.Phone, &c.ConnectionName, &c.Sender, &c.LastMessageAt, &c.LastMessage); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// ListConversationMessages returns newest-first pages. The caller may reverse
// each page for display. Cross-workspace or nonexistent IDs are not found.
func (r *Registry) ListConversationMessages(ctx context.Context, userID, workspaceID, conversationID string, limit, offset int) ([]ConversationMessage, error) {
	if !validPage(limit, offset) {
		return nil, ErrOperationInvalid
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return nil, err
	}
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM saas_conversations WHERE workspace_id=? AND id=?`, workspaceID, conversationID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,kind,body,sent_at,received_at FROM saas_conversation_messages
		WHERE workspace_id=? AND conversation_id=? ORDER BY sent_at DESC,seq DESC LIMIT ? OFFSET ?`, workspaceID, conversationID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConversationMessage{}
	for rows.Next() {
		var m ConversationMessage
		if err := rows.Scan(&m.ID, &m.Kind, &m.Text, &m.SentAt, &m.ReceivedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
