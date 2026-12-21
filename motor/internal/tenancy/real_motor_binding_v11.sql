BEGIN IMMEDIATE;
-- Distinct from synthetic previews and the existing legacy pilot.
CREATE TABLE IF NOT EXISTS saas_real_motor_bindings (
    workspace_id TEXT PRIMARY KEY NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
    worker_id TEXT NOT NULL UNIQUE CHECK (length(worker_id) = 43),
    created_at INTEGER NOT NULL
);
COMMIT;
