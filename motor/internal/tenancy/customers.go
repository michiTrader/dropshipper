package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrOperationInvalid = errors.New("datos de la operación inválidos")

type CustomerInput struct {
	Name  string `json:"nombre"`
	Email string `json:"correo"`
	Phone string `json:"telefono"`
}
type Customer struct {
	ID string `json:"id"`
	CustomerInput
	ArchivedAt *int64 `json:"archivado_en"`
}

const customerColumns = "id,name,email,phone,archived_at"

func validateCustomer(in CustomerInput) (CustomerInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	in.Phone = strings.TrimSpace(in.Phone)
	if !utf8.ValidString(in.Name) || utf8.RuneCountInString(in.Name) < 1 || utf8.RuneCountInString(in.Name) > 120 || strings.ContainsAny(in.Name, "\x00\r\n") {
		return CustomerInput{}, ErrOperationInvalid
	}
	if in.Email != "" {
		addr, err := mail.ParseAddress(in.Email)
		if err != nil || addr.Name != "" || addr.Address != in.Email || len(in.Email) > 254 || strings.ContainsAny(in.Email, "\r\n\x00") {
			return CustomerInput{}, ErrOperationInvalid
		}
	}
	if in.Phone != "" {
		// Require an international-format phone, not a guessed country code.
		if len(in.Phone) < 9 || len(in.Phone) > 16 || in.Phone[0] != '+' || in.Phone[1] == '0' || strings.IndexFunc(in.Phone[1:], func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return CustomerInput{}, ErrOperationInvalid
		}
	}
	return in, nil
}
func scanCustomer(row scanner) (Customer, error) {
	var c Customer
	err := row.Scan(&c.ID, &c.Name, &c.Email, &c.Phone, &c.ArchivedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Customer{}, ErrNotFound
	}
	return c, err
}
func validPage(limit, offset int) bool {
	return limit >= 1 && limit <= 100 && offset >= 0 && offset <= 1000000
}

func (r *Registry) ListCustomers(ctx context.Context, userID, workspaceID string, limit, offset int) ([]Customer, error) {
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
	rows, err := tx.QueryContext(ctx, "SELECT "+customerColumns+" FROM saas_customers WHERE workspace_id=? AND archived_at IS NULL ORDER BY created_at,id LIMIT ? OFFSET ?", workspaceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Customer{}
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
func (r *Registry) GetCustomer(ctx context.Context, userID, workspaceID, id string) (Customer, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Customer{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, false); err != nil {
		return Customer{}, err
	}
	c, err := scanCustomer(tx.QueryRowContext(ctx, "SELECT "+customerColumns+" FROM saas_customers WHERE workspace_id=? AND id=?", workspaceID, id))
	if err != nil {
		return Customer{}, err
	}
	if err = tx.Commit(); err != nil {
		return Customer{}, err
	}
	return c, nil
}
func (r *Registry) SaveCustomer(ctx context.Context, userID, workspaceID, id string, in CustomerInput) (Customer, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Customer{}, err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, true); err != nil {
		return Customer{}, err
	}
	in, err = validateCustomer(in)
	if err != nil {
		return Customer{}, err
	}
	now := time.Now().Unix()
	if id == "" {
		id, err = randomSecret()
		if err != nil {
			return Customer{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO saas_customers(workspace_id,id,name,email,phone,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, workspaceID, id, in.Name, in.Email, in.Phone, now, now)
	} else {
		res, e := tx.ExecContext(ctx, `UPDATE saas_customers SET name=?,email=?,phone=?,updated_at=? WHERE workspace_id=? AND id=? AND archived_at IS NULL`, in.Name, in.Email, in.Phone, now, workspaceID, id)
		if e != nil {
			return Customer{}, e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return Customer{}, e
		}
		if n == 0 {
			return Customer{}, ErrNotFound
		}
	}
	if err != nil {
		return Customer{}, err
	}
	c, err := scanCustomer(tx.QueryRowContext(ctx, "SELECT "+customerColumns+" FROM saas_customers WHERE workspace_id=? AND id=?", workspaceID, id))
	if err != nil {
		return Customer{}, err
	}
	if err = tx.Commit(); err != nil {
		return Customer{}, err
	}
	return c, nil
}
func (r *Registry) ArchiveCustomer(ctx context.Context, userID, workspaceID, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = catalogWorkspace(ctx, tx, userID, workspaceID, true); err != nil {
		return err
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx, `UPDATE saas_customers SET archived_at=COALESCE(archived_at,?),updated_at=CASE WHEN archived_at IS NULL THEN ? ELSE updated_at END WHERE workspace_id=? AND id=?`, now, now, workspaceID, id)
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
	return tx.Commit()
}
