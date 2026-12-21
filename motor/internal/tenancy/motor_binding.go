package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ReserveTestMotor is a trusted provisioner operation, never a browser API.
// Repeated reservations for one workspace retain the same worker ID. A
// reservation by itself neither starts a process nor grants access to data.
func (r *Registry) ReserveTestMotor(ctx context.Context, workspaceID string) (string, error) {
	id, err := randomSecret()
	if err != nil {
		return "", err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO saas_test_motor_bindings
		(workspace_id,worker_id,created_at)
		SELECT id,?,? FROM workspaces WHERE id=?
		ON CONFLICT(workspace_id) DO NOTHING`, id, time.Now().Unix(), workspaceID); err != nil {
		return "", err
	}
	if err = tx.QueryRowContext(ctx, "SELECT worker_id FROM saas_test_motor_bindings WHERE workspace_id=?", workspaceID).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// TestMotorForMember resolves membership and the reservation in one query.
// Empty ID with nil error means accessible workspace, no worker reserved.
func (r *Registry) TestMotorForMember(ctx context.Context, userID, workspaceID string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(b.worker_id,'')
		FROM memberships m JOIN workspaces w ON w.id=m.workspace_id
		LEFT JOIN saas_test_motor_bindings b ON b.workspace_id=w.id
		WHERE m.user_id=? AND w.id=?`, userID, workspaceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}
