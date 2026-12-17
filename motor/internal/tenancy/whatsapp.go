package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A conflicting phone has already been registered in this workspace. Pending
// metadata is never proof of phone ownership or a reservation in other workspaces.
var ErrWhatsAppConflict = errors.New("el número ya está registrado en este negocio")

// WhatsAppConnectionInput is connection metadata, never a provider token,
// authentication credential, pairing code, or proof of ownership.
type WhatsAppConnectionInput struct {
	Name    string `json:"nombre"`
	Phone   string `json:"telefono"`
	Channel string `json:"canal"`
}

type WhatsAppConnection struct {
	ID string `json:"id"`
	WhatsAppConnectionInput
	Status    string `json:"estado"`
	CreatedAt int64  `json:"creado_en"`
}

const whatsappColumns = "id,name,phone,channel,status,created_at"

func validateWhatsAppConnection(in WhatsAppConnectionInput) (WhatsAppConnectionInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if !utf8.ValidString(in.Name) || utf8.RuneCountInString(in.Name) < 1 || utf8.RuneCountInString(in.Name) > 120 ||
		strings.IndexFunc(in.Name, unicode.IsControl) >= 0 ||
		(in.Channel != "cloud_api" && in.Channel != "web") {
		return WhatsAppConnectionInput{}, ErrOperationInvalid
	}
	// Require the canonical E.164-style form, matching the customer-number
	// contract. Do not guess a country prefix or normalize ambiguous digits.
	p := in.Phone
	if len(p) < 9 || len(p) > 16 || p[0] != '+' || p[1] < '1' || p[1] > '9' {
		return WhatsAppConnectionInput{}, ErrOperationInvalid
	}
	for i := 2; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return WhatsAppConnectionInput{}, ErrOperationInvalid
		}
	}
	return in, nil
}

func scanWhatsAppConnection(row scanner) (WhatsAppConnection, error) {
	var c WhatsAppConnection
	err := row.Scan(&c.ID, &c.Name, &c.Phone, &c.Channel, &c.Status, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return WhatsAppConnection{}, ErrNotFound
	}
	return c, err
}

func (r *Registry) ListWhatsAppConnections(ctx context.Context, userID, workspaceID string, limit, offset int) ([]WhatsAppConnection, error) {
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
	rows, err := tx.QueryContext(ctx, "SELECT "+whatsappColumns+" FROM saas_whatsapp_connections WHERE workspace_id=? ORDER BY created_at,id LIMIT ? OFFSET ?", workspaceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WhatsAppConnection{}
	for rows.Next() {
		c, err := scanWhatsAppConnection(rows)
		if err != nil {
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

func (r *Registry) GetWhatsAppConnection(ctx context.Context, userID, workspaceID, id string) (WhatsAppConnection, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return WhatsAppConnection{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return WhatsAppConnection{}, err
	}
	c, err := scanWhatsAppConnection(tx.QueryRowContext(ctx, "SELECT "+whatsappColumns+" FROM saas_whatsapp_connections WHERE workspace_id=? AND id=?", workspaceID, id))
	if err != nil {
		return WhatsAppConnection{}, err
	}
	if err := tx.Commit(); err != nil {
		return WhatsAppConnection{}, err
	}
	return c, nil
}

// SaveWhatsAppConnection registers a pending connection or renames an
// existing pending connection. It cannot bind a real number or activate a
// provider session. A phone and channel become immutable once registered.
func (r *Registry) SaveWhatsAppConnection(ctx context.Context, userID, workspaceID, id string, in WhatsAppConnectionInput) (WhatsAppConnection, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return WhatsAppConnection{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, true); err != nil {
		return WhatsAppConnection{}, err
	}
	in, err = validateWhatsAppConnection(in)
	if err != nil {
		return WhatsAppConnection{}, err
	}
	now := time.Now().Unix()
	if id == "" {
		id, err = randomSecret()
		if err != nil {
			return WhatsAppConnection{}, err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO saas_whatsapp_connections(workspace_id,id,name,phone,channel,status,created_at,updated_at)
			VALUES(?,?,?,?,?,'pending',?,?) ON CONFLICT(workspace_id,phone) DO NOTHING`, workspaceID, id, in.Name, in.Phone, in.Channel, now, now)
		if err != nil {
			return WhatsAppConnection{}, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return WhatsAppConnection{}, err
		}
		if n == 0 {
			return WhatsAppConnection{}, ErrWhatsAppConflict
		}
	} else {
		old, err := scanWhatsAppConnection(tx.QueryRowContext(ctx, "SELECT "+whatsappColumns+" FROM saas_whatsapp_connections WHERE workspace_id=? AND id=?", workspaceID, id))
		if err != nil {
			return WhatsAppConnection{}, err
		}
		if old.Status != "pending" || old.Phone != in.Phone || old.Channel != in.Channel {
			return WhatsAppConnection{}, ErrOperationInvalid
		}
		if _, err := tx.ExecContext(ctx, `UPDATE saas_whatsapp_connections SET name=?,updated_at=? WHERE workspace_id=? AND id=? AND status='pending'`, in.Name, now, workspaceID, id); err != nil {
			return WhatsAppConnection{}, err
		}
	}
	c, err := scanWhatsAppConnection(tx.QueryRowContext(ctx, "SELECT "+whatsappColumns+" FROM saas_whatsapp_connections WHERE workspace_id=? AND id=?", workspaceID, id))
	if err != nil {
		return WhatsAppConnection{}, err
	}
	if err := tx.Commit(); err != nil {
		return WhatsAppConnection{}, err
	}
	return c, nil
}

// DisableWhatsAppConnection is idempotent and does not delete metadata or
// release the local metadata constraint. It removes the encrypted Cloud API
// credential and verified identity claim in the same transaction. No provider
// session is running in this pilot, so there is nothing external to disconnect.
func (r *Registry) DisableWhatsAppConnection(ctx context.Context, userID, workspaceID, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, true); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE saas_whatsapp_connections
		SET updated_at=CASE WHEN status='pending' THEN ? ELSE updated_at END,status='disabled'
		WHERE workspace_id=? AND id=?`, time.Now().Unix(), workspaceID, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM saas_whatsapp_cloud_credentials WHERE workspace_id=? AND connection_id=?", workspaceID, id); err != nil {
		return err
	}
	return tx.Commit()
}
