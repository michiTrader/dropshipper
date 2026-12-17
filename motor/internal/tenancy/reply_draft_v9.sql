BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_reply_drafts (workspace_id TEXT NOT NULL, conversation_id TEXT NOT NULL, body TEXT NOT NULL CHECK(length(body) <= 4000), PRIMARY KEY(workspace_id, conversation_id), FOREIGN KEY(workspace_id,conversation_id) REFERENCES saas_conversations(workspace_id,id) ON DELETE CASCADE);
COMMIT;
