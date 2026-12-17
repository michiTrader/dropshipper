-- A verified credential is separate from unverified WhatsApp metadata. Only
-- the server may insert one after checking the provider and matching the
-- canonical number; uniqueness applies only to verified identities.
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_whatsapp_cloud_credentials (
    workspace_id TEXT NOT NULL,
    connection_id TEXT NOT NULL,
    provider_phone_id TEXT NOT NULL CHECK (
        length(provider_phone_id) BETWEEN 1 AND 64
        AND substr(provider_phone_id,1,1) GLOB '[1-9]'
        AND provider_phone_id NOT GLOB '*[^0-9]*'
    ),
    verified_phone TEXT NOT NULL CHECK (
        length(verified_phone) BETWEEN 9 AND 16
        AND substr(verified_phone,1,1) = '+'
        AND substr(verified_phone,2,1) GLOB '[1-9]'
        AND substr(verified_phone,2) NOT GLOB '*[^0-9]*'
    ),
    token_nonce BLOB NOT NULL CHECK (typeof(token_nonce)='blob' AND length(token_nonce)=12),
    token_ciphertext BLOB NOT NULL CHECK (typeof(token_ciphertext)='blob' AND length(token_ciphertext) BETWEEN 17 AND 16400),
    verified_at INTEGER NOT NULL CHECK (verified_at > 0),
    PRIMARY KEY(workspace_id,connection_id),
    FOREIGN KEY(workspace_id,connection_id) REFERENCES saas_whatsapp_connections(workspace_id,id) ON DELETE CASCADE,
    UNIQUE(provider_phone_id),
    UNIQUE(verified_phone)
);
COMMIT;
