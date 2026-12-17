-- Isolated WhatsApp connection metadata only. No credentials or sessions.
-- Duplicate metadata is prevented only within each workspace, even if disabled.
-- Unverified pending registrations cannot reserve a phone globally: future
-- activation must verify provider ownership and enforce a unique active identity.
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_whatsapp_connections (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    phone TEXT NOT NULL CHECK (
        length(phone) BETWEEN 9 AND 16
        AND substr(phone,1,1) = '+'
        AND substr(phone,2,1) GLOB '[1-9]'
        AND substr(phone,2) NOT GLOB '*[^0-9]*'
    ),
    channel TEXT NOT NULL CHECK (channel IN ('cloud_api','web')),
    status TEXT NOT NULL CHECK (status IN ('pending','disabled')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY(workspace_id,id),
    UNIQUE(workspace_id,phone)
);
CREATE INDEX IF NOT EXISTS saas_whatsapp_workspace_idx
    ON saas_whatsapp_connections(workspace_id,created_at,id);
COMMIT;
