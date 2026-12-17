-- First operational entities in the independent SaaS pilot database.
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_customers (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    email TEXT NOT NULL CHECK (length(email) <= 254),
    phone TEXT NOT NULL CHECK (length(phone) <= 16),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    archived_at INTEGER,
    PRIMARY KEY(workspace_id,id)
);
CREATE INDEX IF NOT EXISTS saas_customer_list_idx ON saas_customers(workspace_id,archived_at,created_at,id);
CREATE TABLE IF NOT EXISTS saas_orders (
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    customer_id TEXT NOT NULL,
    request_key TEXT NOT NULL CHECK (length(request_key) BETWEEN 16 AND 128),
    request_hash TEXT NOT NULL CHECK (length(request_hash) = 64),
    status TEXT NOT NULL CHECK (status = 'draft'),
    currency TEXT NOT NULL CHECK (length(currency) = 3),
    total_minor INTEGER NOT NULL CHECK (typeof(total_minor)='integer' AND total_minor BETWEEN 0 AND 1000000000000000),
    created_at INTEGER NOT NULL,
    PRIMARY KEY(workspace_id,id),
    UNIQUE(workspace_id,request_key),
    FOREIGN KEY(workspace_id,customer_id) REFERENCES saas_customers(workspace_id,id)
);
CREATE INDEX IF NOT EXISTS saas_order_list_idx ON saas_orders(workspace_id,created_at,id);
CREATE TABLE IF NOT EXISTS saas_order_lines (
    workspace_id TEXT NOT NULL,
    order_id TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position BETWEEN 0 AND 49),
    item_id TEXT NOT NULL,
    item_name TEXT NOT NULL,
    item_kind TEXT NOT NULL CHECK (item_kind IN ('product','service')),
    quantity INTEGER NOT NULL CHECK (typeof(quantity)='integer' AND quantity BETWEEN 1 AND 1000),
    unit_price_minor INTEGER NOT NULL CHECK (typeof(unit_price_minor)='integer' AND unit_price_minor BETWEEN 0 AND 1000000000000),
    PRIMARY KEY(workspace_id,order_id,position),
    UNIQUE(workspace_id,order_id,item_id),
    FOREIGN KEY(workspace_id,order_id) REFERENCES saas_orders(workspace_id,id) ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,item_id) REFERENCES saas_catalog_items(workspace_id,id)
);
COMMIT;
