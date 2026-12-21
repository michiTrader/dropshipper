package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ReserveRealMotorForOwner is a trusted provisioning operation. It never starts
// a process, imports data, or accepts a caller-supplied worker identity.
func (r *Registry) ReserveRealMotorForOwner(ctx context.Context, userID, workspaceID string) (string, error) {
	id, err := randomSecret()
	if err != nil {
		return "", err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO saas_real_motor_bindings
      (workspace_id,worker_id,created_at)
      SELECT workspace_id,?,? FROM memberships WHERE user_id=? AND workspace_id=? AND role='owner'
      ON CONFLICT(workspace_id) DO NOTHING`, id, time.Now().Unix(), userID, workspaceID); err != nil {
		return "", err
	}
	err = tx.QueryRowContext(ctx, `SELECT b.worker_id FROM saas_real_motor_bindings b
      JOIN memberships m ON m.workspace_id=b.workspace_id
      WHERE m.user_id=? AND m.workspace_id=? AND m.role='owner'`, userID, workspaceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// RealMotorForOwner returns an empty ID for an owner without a reservation.
func (r *Registry) RealMotorForOwner(ctx context.Context, userID, workspaceID string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(b.worker_id,'')
      FROM memberships m LEFT JOIN saas_real_motor_bindings b ON b.workspace_id=m.workspace_id
      WHERE m.user_id=? AND m.workspace_id=? AND m.role='owner'`, userID, workspaceID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

// IsRealMotorReserved is a trusted operator/broker check, not an account API.
// It verifies that a worker has a workspace binding and an existing owner.
func (r *Registry) IsRealMotorReserved(ctx context.Context, id string) (bool, error) {
	var found bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM saas_real_motor_bindings b
		JOIN memberships m ON m.workspace_id=b.workspace_id
		WHERE b.worker_id=? AND m.role='owner'
	)`, id).Scan(&found)
	return found, err
}
