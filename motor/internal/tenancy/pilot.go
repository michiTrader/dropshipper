package tenancy

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"
)

//go:embed pilot_v8.sql
var schemaV8 string

// PreparePilotOwner provisions a single, independent owner. Restarting the
// pilot revokes all of its sessions, including those issued before key rotation.
// It never associates a Google identity or a prior business automatically.
func (r *Registry) PreparePilotOwner(ctx context.Context) (User, error) {
	return r.PreparePilotOwnerForAuth(ctx, "")
}

// A nonempty fingerprint identifies an unchanged private Google policy.
// On first use, policy changes, or fallback to legacy key-only mode, revoke
// old sessions. Routine restarts of the same Google policy preserve them.
func (r *Registry) PreparePilotOwnerForAuth(ctx context.Context, fingerprint string) (User, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var u User
	err = tx.QueryRowContext(ctx, `SELECT u.id,u.display_name FROM users u JOIN saas_pilot_owner p ON p.user_id=u.id WHERE p.singleton=1`).Scan(&u.ID, &u.DisplayName)
	if errors.Is(err, sql.ErrNoRows) {
		u.ID, err = randomSecret()
		if err != nil {
			return User{}, err
		}
		u.DisplayName = "Propietario"
		if _, err = tx.ExecContext(ctx, "INSERT INTO users VALUES (?,?,?)", u.ID, u.DisplayName, time.Now().Unix()); err != nil {
			return User{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO saas_pilot_owner(singleton,user_id) VALUES (1,?)", u.ID); err != nil {
			return User{}, err
		}
	} else if err != nil {
		return User{}, err
	}
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT fingerprint FROM saas_pilot_auth_policy WHERE singleton=1").Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	if fingerprint == "" || previous != fingerprint {
		if _, err = tx.ExecContext(ctx, "UPDATE user_sessions SET revoked_at=max(created_at,?) WHERE user_id=? AND revoked_at IS NULL", time.Now().Unix(), u.ID); err != nil {
			return User{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO saas_pilot_auth_policy(singleton,fingerprint) VALUES(1,?) ON CONFLICT(singleton) DO UPDATE SET fingerprint=excluded.fingerprint", fingerprint); err != nil {
		return User{}, err
	}
	if err = tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

// IsPilotOwner separates local pilot sessions from the Google-only mode.
func (r *Registry) IsPilotOwner(ctx context.Context, userID string) (bool, error) {
	var found int
	err := r.db.QueryRowContext(ctx, "SELECT count(*) FROM saas_pilot_owner WHERE singleton=1 AND user_id=?", userID).Scan(&found)
	return found == 1, err
}
