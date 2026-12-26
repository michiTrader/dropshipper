-- Durable, inbound-only WhatsApp Cloud conversations isolated by workspace
-- and connection. A claim epoch survives token refresh but not disconnection.
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_whatsapp_cloud_route_epochs (
    workspace_id TEXT NOT NULL,
    connection_id TEXT NOT NULL,
    claimed_at INTEGER NOT NULL CHECK (claimed_at > 0),
    PRIMARY KEY(workspace_id,connection_id),
    FOREIGN KEY(workspace_id,connection_id)
        REFERENCES saas_whatsapp_cloud_credentials(workspace_id,connection_id) ON DELETE CASCADE
);
INSERT OR IGNORE INTO saas_whatsapp_cloud_route_epochs(workspace_id,connection_id,claimed_at)
    SELECT workspace_id,connection_id,verified_at FROM saas_whatsapp_cloud_credentials;
CREATE TRIGGER IF NOT EXISTS saas_whatsapp_cloud_claim_epoch
AFTER INSERT ON saas_whatsapp_cloud_credentials
BEGIN
    INSERT INTO saas_whatsapp_cloud_route_epochs(workspace_id,connection_id,claimed_at)
        VALUES(NEW.workspace_id,NEW.connection_id,NEW.verified_at);
END;
-- Hash-only global replay receipts deliberately survive workspace deletion.
-- No sender, plaintext message, provider ID, or workspace ID is retained here.
CREATE TABLE IF NOT EXISTS saas_inbound_message_receipts (
    receipt_hash TEXT PRIMARY KEY CHECK (
        length(receipt_hash)=64 AND receipt_hash NOT GLOB '*[^0-9a-f]*'
    )
);
CREATE TABLE IF NOT EXISTS saas_conversations (
    workspace_id TEXT NOT NULL,
    id TEXT NOT NULL,
    connection_id TEXT NOT NULL,
    sender TEXT NOT NULL CHECK (
        length(sender) BETWEEN 9 AND 16 AND substr(sender,1,1) = '+'
        AND substr(sender,2,1) GLOB '[1-9]' AND substr(sender,2) NOT GLOB '*[^0-9]*'
    ),
    last_message_at INTEGER NOT NULL CHECK (last_message_at > 0),
    PRIMARY KEY(workspace_id,id),
    UNIQUE(workspace_id,connection_id,sender),
    FOREIGN KEY(workspace_id,connection_id)
        REFERENCES saas_whatsapp_connections(workspace_id,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS saas_conversations_recent_idx
    ON saas_conversations(workspace_id,last_message_at DESC,id);
CREATE TABLE IF NOT EXISTS saas_conversation_messages (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id TEXT NOT NULL,
    conversation_id TEXT NOT NULL,
    id TEXT NOT NULL,
    provider_phone_id TEXT NOT NULL CHECK (
        length(provider_phone_id) BETWEEN 1 AND 64
        AND substr(provider_phone_id,1,1) GLOB '[1-9]'
        AND provider_phone_id NOT GLOB '*[^0-9]*'
    ),
    provider_message_id TEXT NOT NULL CHECK (length(provider_message_id) BETWEEN 1 AND 512),
    kind TEXT NOT NULL CHECK (kind IN ('text','unsupported')),
    body TEXT NOT NULL CHECK (
        (kind='text' AND length(body) BETWEEN 1 AND 4096) OR
        (kind='unsupported' AND length(body)=0)
    ),
    sent_at INTEGER NOT NULL CHECK (sent_at > 0),
    received_at INTEGER NOT NULL CHECK (received_at > 0),
    UNIQUE(workspace_id,id),
    UNIQUE(provider_phone_id,provider_message_id),
    FOREIGN KEY(workspace_id,conversation_id)
        REFERENCES saas_conversations(workspace_id,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS saas_conversation_messages_recent_idx
    ON saas_conversation_messages(workspace_id,conversation_id,sent_at DESC,seq DESC);
COMMIT;
