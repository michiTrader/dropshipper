package tenancy

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ResolvePilotGoogleIdentity links an explicitly authorized, verified Google
// account to the one existing pilot owner. Never merge users by email and
// never create a new owner, workspace or business. The first successful link
// pins the stable provider subject; later email changes cannot rebind it.
func (r *Registry) ResolvePilotGoogleIdentity(ctx context.Context, ownerID, subject, email string) (User, error) {
	if ownerID == "" || strings.TrimSpace(subject) == "" || len(subject) > 255 || strings.TrimSpace(email) == "" {
		return User{}, ErrNotFound
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var u User
	err = tx.QueryRowContext(ctx, "SELECT u.id,u.display_name FROM users u JOIN saas_pilot_owner p ON p.user_id=u.id WHERE p.singleton=1 AND u.id=?", ownerID).Scan(&u.ID, &u.DisplayName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	var count int
	var pinned string
	if err = tx.QueryRowContext(ctx, "SELECT count(*),COALESCE(min(subject),'') FROM auth_identities WHERE provider='google' AND user_id=?", ownerID).Scan(&count, &pinned); err != nil {
		return User{}, err
	}
	if count > 1 || (count == 1 && pinned != subject) {
		return User{}, ErrNotFound
	}
	if count == 0 {
		var assigned int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM auth_identities WHERE provider='google' AND subject=?", subject).Scan(&assigned); err != nil {
			return User{}, err
		}
		if assigned != 0 {
			return User{}, ErrNotFound
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO auth_identities VALUES ('google',?,?,?,?)", subject, ownerID, email, time.Now().Unix())
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE auth_identities SET email=? WHERE provider='google' AND subject=? AND user_id=?", email, subject, ownerID)
	}
	if err != nil {
		return User{}, err
	}
	if err = tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}
