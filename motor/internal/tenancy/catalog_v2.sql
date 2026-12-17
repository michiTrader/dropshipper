-- Tenant-scoped pilot catalog, separate from the legacy Motor database.
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_catalog_items (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('product','service')),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    description TEXT NOT NULL CHECK (length(description) <= 4000),
    price_minor INTEGER NOT NULL CHECK (typeof(price_minor) = 'integer' AND price_minor BETWEEN 0 AND 1000000000000),
    currency TEXT NOT NULL CHECK (length(currency) = 3),
    stock INTEGER CHECK (stock IS NULL OR (kind = 'product' AND typeof(stock) = 'integer' AND stock BETWEEN 0 AND 1000000000)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    archived_at INTEGER,
    PRIMARY KEY (workspace_id, id)
);
CREATE INDEX IF NOT EXISTS saas_catalog_list_idx ON saas_catalog_items(workspace_id, archived_at, created_at, id);
COMMIT;
