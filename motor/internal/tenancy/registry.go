// Package tenancy owns account and workspace metadata and the isolated pilot
// catalog and draft operations. It must never open or imply access to the legacy Motor database.
package tenancy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed registry_v1.sql
var schemaV1 string

//go:embed catalog_v2.sql
var schemaV2 string

//go:embed operations_v3.sql
var schemaV3 string

//go:embed whatsapp_v4.sql
var schemaV4 string

//go:embed whatsapp_cloud_v5.sql
var schemaV5 string

//go:embed inbox_v6.sql
var schemaV6 string

//go:embed reply_draft_v9.sql
var schemaV9 string

//go:embed motor_binding_v10.sql
var schemaV10 string

//go:embed real_motor_binding_v11.sql
var schemaV11 string

//go:embed pilot_auth_policy_v12.sql
var schemaV12 string

var ErrNotFound = errors.New("cuenta, negocio o sesión no encontrado")

type Registry struct{ db *sql.DB }

type User struct {
	ID          string `json:"id"`
	DisplayName string `json:"nombre"`
}

type Workspace struct {
	ID       string `json:"id"`
	Name     string `json:"nombre"`
	Type     string `json:"tipo"`
	Currency string `json:"moneda"`
	Role     string `json:"rol"`
}

// Open expects a dedicated registry file in a private directory, not a
// business database. Reject the known legacy DB filename explicitly.
func Open(path string) (*Registry, error) {
	if filepath.Base(path) == "dropshipper.db" || path == "" {
		return nil, errors.New("usa una base de registro independiente")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := "file:" + (&url.URL{Path: abs}).EscapedPath() + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Never silently add registry tables to a non-registry operational DB.
	var legacy int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('contacts','messages','orders','settings','products')").Scan(&legacy); err != nil || legacy != 0 {
		db.Close()
		if err == nil {
			err = errors.New("la base contiene tablas de un negocio existente")
		}
		return nil, err
	}
	if _, err := db.Exec(schemaV1); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV2); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV3); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV4); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV5); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV6); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV7); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV8); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV9); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV10); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV11); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV12); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaV13); err != nil {
		db.Close()
		return nil, err
	}
	return &Registry{db: db}, nil
}

func (r *Registry) Close() error { return r.db.Close() }

func randomSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func digest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// ResolveGoogleIdentity is an internal operation. Only call it after the
// server has verified the OIDC token, nonce, audience and verified email.
// Email is never used to look up or merge an existing identity.
func (r *Registry) ResolveGoogleIdentity(ctx context.Context, subject, email, displayName string) (User, error) {
	if strings.TrimSpace(subject) == "" || strings.TrimSpace(email) == "" {
		return User{}, errors.New("identidad Google incompleta")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var u User
	err = tx.QueryRowContext(ctx, `SELECT u.id, u.display_name FROM users u
		JOIN auth_identities i ON i.user_id=u.id WHERE i.provider='google' AND i.subject=?`, subject).Scan(&u.ID, &u.DisplayName)
	switch {
	case err == nil:
		_, err = tx.ExecContext(ctx, "UPDATE auth_identities SET email=? WHERE provider='google' AND subject=?", email, subject)
	case errors.Is(err, sql.ErrNoRows):
		u.ID, err = randomSecret()
		if err != nil {
			return User{}, err
		}
		u.DisplayName = displayName
		now := time.Now().Unix()
		if _, err = tx.ExecContext(ctx, "INSERT INTO users VALUES (?, ?, ?)", u.ID, u.DisplayName, now); err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO auth_identities VALUES ('google', ?, ?, ?, ?)", subject, u.ID, email, now)
		}
	}
	if err != nil {
		return User{}, err
	}
	if err = tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

func (r *Registry) CreateWorkspace(ctx context.Context, userID, name, kind, currency string) (Workspace, error) {
	return r.createWorkspace(ctx, userID, name, kind, currency, false)
}

// CreatePilotWorkspaceWithTestMotor atomically reserves a synthetic worker
// only for the private pilot owner. The limit is enforced within the same
// serialized SQLite transaction as workspace creation.
func (r *Registry) CreatePilotWorkspaceWithTestMotor(ctx context.Context, userID, name, kind, currency string) (Workspace, error) {
	return r.createWorkspace(ctx, userID, name, kind, currency, true)
}

var ErrTestMotorCapacity = errors.New("límite de ocho instancias de prueba")

func (r *Registry) createWorkspace(ctx context.Context, userID, name, kind, currency string, testMotor bool) (Workspace, error) {
	name = strings.TrimSpace(name)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		currency = "COP"
	}
	if name == "" || len([]rune(name)) > 120 || (kind != "products" && kind != "services" && kind != "mixed") ||
		len(currency) != 3 || strings.IndexFunc(currency, func(c rune) bool { return c < 'A' || c > 'Z' }) >= 0 {
		return Workspace{}, errors.New("nombre, tipo o moneda inválidos")
	}
	id, err := randomSecret()
	if err != nil {
		return Workspace{}, err
	}
	w := Workspace{ID: id, Name: name, Type: kind, Currency: currency, Role: "owner"}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Workspace{}, err
	}
	defer tx.Rollback()
	if testMotor {
		var pilot int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM saas_pilot_owner WHERE singleton=1 AND user_id=?", userID).Scan(&pilot); err != nil {
			return Workspace{}, err
		}
		if pilot != 1 {
			return Workspace{}, ErrNotFound
		}
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM saas_test_motor_bindings b JOIN memberships m ON m.workspace_id=b.workspace_id WHERE m.user_id=? AND m.role='owner'", userID).Scan(&count); err != nil {
			return Workspace{}, err
		}
		if count >= 8 {
			return Workspace{}, ErrTestMotorCapacity
		}
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, "INSERT INTO workspaces VALUES (?, ?, ?, ?, ?)", id, name, kind, currency, now); err != nil {
		return Workspace{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO memberships VALUES (?, ?, 'owner', ?)", id, userID, now); err != nil {
		return Workspace{}, err
	}
	if testMotor {
		worker, e := randomSecret()
		if e != nil {
			return Workspace{}, e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO saas_test_motor_bindings (workspace_id,worker_id,created_at) VALUES (?,?,?)", id, worker, now); e != nil {
			return Workspace{}, e
		}
	}
	if err := tx.Commit(); err != nil {
		return Workspace{}, err
	}
	return w, nil
}

const workspaceQuery = `SELECT w.id, w.name, w.business_type, w.currency, m.role
	FROM workspaces w JOIN memberships m ON m.workspace_id=w.id WHERE m.user_id=?`

func (r *Registry) Workspaces(ctx context.Context, userID string) ([]Workspace, error) {
	rows, err := r.db.QueryContext(ctx, workspaceQuery+" ORDER BY w.created_at, w.id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Workspace{}
	for rows.Next() {
		var w Workspace
		if err := rows.Scan(&w.ID, &w.Name, &w.Type, &w.Currency, &w.Role); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *Registry) Workspace(ctx context.Context, userID, workspaceID string) (Workspace, error) {
	var w Workspace
	err := r.db.QueryRowContext(ctx, workspaceQuery+" AND w.id=?", userID, workspaceID).
		Scan(&w.ID, &w.Name, &w.Type, &w.Currency, &w.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	return w, err
}

// IssueSession returns an opaque secret exactly once, to the cookie writer.
func (r *Registry) IssueSession(ctx context.Context, userID string, lifetime time.Duration) (string, error) {
	if lifetime < time.Second || lifetime > 30*24*time.Hour {
		return "", errors.New("duración de sesión inválida")
	}
	secret, err := randomSecret()
	if err != nil {
		return "", err
	}
	now := time.Now()
	_, err = r.db.ExecContext(ctx, "INSERT INTO user_sessions VALUES (?, ?, ?, ?, NULL)",
		digest(secret), userID, now.Unix(), now.Add(lifetime).Unix())
	if err != nil {
		return "", err
	}
	return secret, nil
}

func (r *Registry) SessionUser(ctx context.Context, secret string) (User, error) {
	if len(secret) != 43 {
		return User{}, ErrNotFound
	}
	var u User
	err := r.db.QueryRowContext(ctx, `SELECT u.id, u.display_name FROM users u
		JOIN user_sessions s ON s.user_id=u.id WHERE s.token_hash=? AND s.revoked_at IS NULL AND s.expires_at>?`,
		digest(secret), time.Now().Unix()).Scan(&u.ID, &u.DisplayName)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (r *Registry) RevokeSession(ctx context.Context, secret string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE user_sessions SET revoked_at=? WHERE token_hash=? AND revoked_at IS NULL", time.Now().Unix(), digest(secret))
	return err
}
