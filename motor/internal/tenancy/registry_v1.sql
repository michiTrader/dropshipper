-- Registry for account and workspace metadata. Apply only to a new registry DB,
-- not to any existing workspace's dropshipper.db. Runtime wiring is a later PR.
-- Every connection must enable PRAGMA foreign_keys = ON.
BEGIN IMMEDIATE;

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

-- A verified OIDC provider+subject is the stable external identity.
-- Email is metadata, intentionally not unique and never an account-link key.
CREATE TABLE IF NOT EXISTS auth_identities (
    provider TEXT NOT NULL CHECK (provider = 'google'),
    subject TEXT NOT NULL CHECK (length(subject) > 0),
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    email TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (provider, subject)
);
CREATE INDEX IF NOT EXISTS auth_identity_user_idx ON auth_identities(user_id);

CREATE TABLE IF NOT EXISTS workspaces (
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    business_type TEXT NOT NULL CHECK (business_type IN ('products', 'services', 'mixed')),
    currency TEXT NOT NULL DEFAULT 'COP' CHECK (length(currency) = 3),
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS memberships (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('owner', 'member')),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX IF NOT EXISTS membership_user_idx ON memberships(user_id, workspace_id);

-- Store a digest of a random opaque session secret, never the raw cookie.
-- All times are UTC Unix seconds. Login and all session checks must also
-- enforce expiration, revocation and workspace membership in application code.
CREATE TABLE IF NOT EXISTS user_sessions (
    token_hash TEXT PRIMARY KEY NOT NULL CHECK (
        length(token_hash) = 64 AND token_hash NOT GLOB '*[^0-9a-f]*'
    ),
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL CHECK (expires_at > created_at),
    revoked_at INTEGER CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);
CREATE INDEX IF NOT EXISTS session_user_idx ON user_sessions(user_id);

COMMIT;
