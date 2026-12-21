BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS private_team_users (
 user_id TEXT PRIMARY KEY NOT NULL REFERENCES users(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS google_sessions (
 token_hash TEXT PRIMARY KEY NOT NULL REFERENCES user_sessions(token_hash) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS workspace_invites (
 id TEXT PRIMARY KEY NOT NULL,
 workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 email TEXT NOT NULL,
 created_by TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 created_at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL,
 UNIQUE(workspace_id,email)
);
CREATE INDEX IF NOT EXISTS workspace_invite_email_idx ON workspace_invites(email,expires_at);
COMMIT;
