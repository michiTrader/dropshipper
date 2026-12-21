BEGIN IMMEDIATE;
-- A permanent reservation, not a running worker. No address, secret or
-- filesystem path belongs in the browser-controlled workspace registry.
CREATE TABLE IF NOT EXISTS saas_test_motor_bindings (
    workspace_id TEXT PRIMARY KEY NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
    worker_id TEXT NOT NULL UNIQUE CHECK (length(worker_id) = 43),
    created_at INTEGER NOT NULL
);
COMMIT;
