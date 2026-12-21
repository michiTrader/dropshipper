package tenancy

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"regexp"
	"strings"
	"time"
)

//go:embed team_v13.sql
var schemaV13 string

var gmailAddress = regexp.MustCompile(`^[a-z0-9][a-z0-9.]{0,63}@gmail\.com$`)
var ErrTeamConflict = errors.New("invitación o propiedad no válida")

type TeamMember struct {
	ID    string `json:"id"`
	Name  string `json:"nombre"`
	Email string `json:"correo"`
	Role  string `json:"rol"`
}
type TeamInvite struct {
	ID        string `json:"id"`
	Workspace string `json:"negocio_id"`
	Name      string `json:"negocio"`
	Email     string `json:"correo"`
	Expires   int64  `json:"vence"`
}
type Team struct {
	Members []TeamMember `json:"miembros"`
	Invites []TeamInvite `json:"invitaciones"`
}

func ownerCheck(ctx context.Context, tx *sql.Tx, user, workspace string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships WHERE workspace_id=? AND user_id=? AND role='owner'", workspace, user).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}

func (r *Registry) TeamUser(ctx context.Context, user string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, "SELECT count(*) FROM private_team_users WHERE user_id=?", user).Scan(&n)
	return n == 1, err
}

// ResolveInvitedGoogle only enrolls an independently verified Gmail identity
// when explicitly invited by a current owner. Existing private identities use
// their immutable Google subject; never merge accounts by email.
func (r *Registry) ResolveInvitedGoogle(ctx context.Context, subject, email, name string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !gmailAddress.MatchString(email) || strings.TrimSpace(subject) == "" || len(subject) > 255 {
		return User{}, ErrNotFound
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var u User
	err = tx.QueryRowContext(ctx, `SELECT u.id,u.display_name FROM users u JOIN auth_identities i ON i.user_id=u.id JOIN private_team_users t ON t.user_id=u.id WHERE i.provider='google' AND i.subject=?`, subject).Scan(&u.ID, &u.DisplayName)
	if err == nil {
		if _, err = tx.ExecContext(ctx, "UPDATE auth_identities SET email=? WHERE provider='google' AND subject=?", email, subject); err != nil {
			return User{}, err
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		var n int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM workspace_invites i JOIN memberships m ON m.workspace_id=i.workspace_id AND m.user_id=i.created_by AND m.role='owner' WHERE i.email=? AND i.expires_at>?`, email, time.Now().Unix()).Scan(&n); err != nil {
			return User{}, err
		}
		if n == 0 {
			return User{}, ErrNotFound
		}
		// Refuse a subject or email already attached to any existing account.
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM auth_identities WHERE provider='google' AND (subject=? OR lower(email)=?)", subject, email).Scan(&n); err != nil {
			return User{}, err
		}
		if n != 0 {
			return User{}, ErrNotFound
		}
		u.ID, err = randomSecret()
		if err != nil {
			return User{}, err
		}
		u.DisplayName = strings.TrimSpace(name)
		if len([]rune(u.DisplayName)) > 120 {
			u.DisplayName = string([]rune(u.DisplayName)[:120])
		}
		if u.DisplayName == "" {
			u.DisplayName = email
		}
		now := time.Now().Unix()
		if _, err = tx.ExecContext(ctx, "INSERT INTO users VALUES(?,?,?)", u.ID, u.DisplayName, now); err != nil {
			return User{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO auth_identities VALUES('google',?,?,?,?)", subject, u.ID, email, now); err != nil {
			return User{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO private_team_users VALUES(?)", u.ID); err != nil {
			return User{}, err
		}
	} else {
		return User{}, err
	}
	if err = tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

func (r *Registry) IssueGoogleSession(ctx context.Context, user string, lifetime time.Duration) (string, error) {
	if lifetime < time.Second || lifetime > 30*24*time.Hour {
		return "", ErrTeamConflict
	}
	secret, err := randomSecret()
	if err != nil {
		return "", err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	now := time.Now()
	if _, err = tx.ExecContext(ctx, "INSERT INTO user_sessions VALUES(?,?,?,?,NULL)", digest(secret), user, now.Unix(), now.Add(lifetime).Unix()); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO google_sessions VALUES(?)", digest(secret)); err != nil {
		return "", err
	}
	return secret, tx.Commit()
}

func (r *Registry) GoogleSession(ctx context.Context, secret, user string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM google_sessions g JOIN user_sessions s ON s.token_hash=g.token_hash WHERE s.token_hash=? AND s.user_id=? AND s.revoked_at IS NULL AND s.expires_at>?`, digest(secret), user, time.Now().Unix()).Scan(&n)
	return n == 1, err
}

func (r *Registry) Invite(ctx context.Context, owner, workspace, email string) (TeamInvite, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !gmailAddress.MatchString(email) {
		return TeamInvite{}, ErrTeamConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return TeamInvite{}, err
	}
	defer tx.Rollback()
	if err = ownerCheck(ctx, tx, owner, workspace); err != nil {
		return TeamInvite{}, err
	}
	var n int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM memberships m JOIN auth_identities a ON a.user_id=m.user_id WHERE m.workspace_id=? AND lower(a.email)=?`, workspace, email).Scan(&n); err != nil {
		return TeamInvite{}, err
	}
	if n != 0 {
		return TeamInvite{}, ErrTeamConflict
	}
	now := time.Now().Unix()
	if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_invites WHERE workspace_id=? AND expires_at<=?", workspace, now); err != nil {
		return TeamInvite{}, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM workspace_invites WHERE workspace_id=?", workspace).Scan(&n); err != nil {
		return TeamInvite{}, err
	}
	if n >= 20 {
		return TeamInvite{}, ErrTeamConflict
	}
	id, err := randomSecret()
	if err != nil {
		return TeamInvite{}, err
	}
	invite := TeamInvite{ID: id, Workspace: workspace, Email: email, Expires: now + 7*86400}
	if err = tx.QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id=?", workspace).Scan(&invite.Name); err != nil {
		return TeamInvite{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO workspace_invites VALUES(?,?,?,?,?,?) ON CONFLICT(workspace_id,email) DO UPDATE SET id=excluded.id,created_by=excluded.created_by,created_at=excluded.created_at,expires_at=excluded.expires_at", id, workspace, email, owner, now, invite.Expires); err != nil {
		return TeamInvite{}, err
	}
	return invite, tx.Commit()
}

func scanInvites(rows *sql.Rows) ([]TeamInvite, error) {
	defer rows.Close()
	out := []TeamInvite{}
	for rows.Next() {
		var a TeamInvite
		if err := rows.Scan(&a.ID, &a.Workspace, &a.Name, &a.Email, &a.Expires); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

const inviteSelect = `SELECT i.id,i.workspace_id,w.name,i.email,i.expires_at FROM workspace_invites i JOIN workspaces w ON w.id=i.workspace_id JOIN memberships o ON o.workspace_id=i.workspace_id AND o.user_id=i.created_by AND o.role='owner'`

func (r *Registry) PendingInvites(ctx context.Context, user string) ([]TeamInvite, error) {
	rows, err := r.db.QueryContext(ctx, inviteSelect+` JOIN auth_identities a ON a.provider='google' AND lower(a.email)=i.email WHERE a.user_id=? AND i.expires_at>? ORDER BY i.created_at`, user, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	return scanInvites(rows)
}
func (r *Registry) AcceptInvite(ctx context.Context, user, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var workspace string
	err = tx.QueryRowContext(ctx, `SELECT i.workspace_id FROM workspace_invites i JOIN memberships o ON o.workspace_id=i.workspace_id AND o.user_id=i.created_by AND o.role='owner' JOIN auth_identities a ON a.provider='google' AND lower(a.email)=i.email WHERE i.id=? AND a.user_id=? AND i.expires_at>?`, id, user, time.Now().Unix()).Scan(&workspace)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO memberships VALUES(?,?,'member',?) ON CONFLICT(workspace_id,user_id) DO NOTHING", workspace, user, time.Now().Unix()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_invites WHERE id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *Registry) WorkspaceTeam(ctx context.Context, owner, workspace string) (Team, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Team{}, err
	}
	defer tx.Rollback()
	if err = ownerCheck(ctx, tx, owner, workspace); err != nil {
		return Team{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT u.id,u.display_name,COALESCE((SELECT a.email FROM auth_identities a WHERE a.user_id=u.id AND a.provider='google' LIMIT 1),''),m.role FROM memberships m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? ORDER BY m.role DESC,u.display_name`, workspace)
	if err != nil {
		return Team{}, err
	}
	team := Team{Members: []TeamMember{}, Invites: []TeamInvite{}}
	for rows.Next() {
		var a TeamMember
		if err = rows.Scan(&a.ID, &a.Name, &a.Email, &a.Role); err != nil {
			rows.Close()
			return Team{}, err
		}
		team.Members = append(team.Members, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return Team{}, err
	}
	invites, err := tx.QueryContext(ctx, inviteSelect+" WHERE i.workspace_id=? AND i.expires_at>? ORDER BY i.created_at", workspace, time.Now().Unix())
	if err != nil {
		return Team{}, err
	}
	team.Invites, err = scanInvites(invites)
	if err != nil {
		return Team{}, err
	}
	return team, tx.Commit()
}
func (r *Registry) CancelInvite(ctx context.Context, owner, workspace, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = ownerCheck(ctx, tx, owner, workspace); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM workspace_invites WHERE workspace_id=? AND id=?", workspace, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}
func (r *Registry) RemoveMember(ctx context.Context, owner, workspace, target string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = ownerCheck(ctx, tx, owner, workspace); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM memberships WHERE workspace_id=? AND user_id=? AND role='member'", workspace, target)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}
func (r *Registry) TransferWorkspace(ctx context.Context, owner, workspace, target, confirmation string, keep bool) error {
	if owner == target {
		return ErrTeamConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = ownerCheck(ctx, tx, owner, workspace); err != nil {
		return err
	}
	var name string
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id=?", workspace).Scan(&name); err != nil {
		return err
	}
	if name != confirmation {
		return ErrTeamConflict
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM memberships m JOIN auth_identities a ON a.user_id=m.user_id AND a.provider='google' WHERE m.workspace_id=? AND m.user_id=? AND m.role='member' AND (EXISTS(SELECT 1 FROM private_team_users t WHERE t.user_id=m.user_id) OR EXISTS(SELECT 1 FROM saas_pilot_owner p WHERE p.user_id=m.user_id))`, workspace, target).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return ErrTeamConflict
	}
	// Exactly one owner, same workspace ID, all dependent data/bindings unchanged.
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships WHERE workspace_id=? AND role='owner'", workspace).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return ErrTeamConflict
	}
	if keep {
		_, err = tx.ExecContext(ctx, "UPDATE memberships SET role='member' WHERE workspace_id=? AND user_id=?", workspace, owner)
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM memberships WHERE workspace_id=? AND user_id=?", workspace, owner)
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE memberships SET role='owner' WHERE workspace_id=? AND user_id=?", workspace, target); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_invites WHERE workspace_id=?", workspace); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *Registry) RenameWorkspace(ctx context.Context, owner, workspace, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return ErrTeamConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = ownerCheck(ctx, tx, owner, workspace); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE workspaces SET name=? WHERE id=?", name, workspace); err != nil {
		return err
	}
	return tx.Commit()
}

// Validate startup binding after an owner transfer, without relying on the
// bootstrap pilot owner or on an untrusted requested workspace.
func (r *Registry) HasPrivateWorkspaceOwner(ctx context.Context, workspace string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM memberships m WHERE m.workspace_id=? AND m.role='owner' AND (EXISTS(SELECT 1 FROM saas_pilot_owner p WHERE p.user_id=m.user_id) OR EXISTS(SELECT 1 FROM private_team_users t WHERE t.user_id=m.user_id))`, workspace).Scan(&n)
	return n == 1, err
}
