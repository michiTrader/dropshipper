-- Per-workspace assistant preferences only; no provider credentials, jobs,
-- prompts generated from customer data or automated actions are stored here.
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_assistant_settings (
    workspace_id TEXT PRIMARY KEY NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    display_name TEXT NOT NULL CHECK (length(trim(display_name)) BETWEEN 1 AND 80 AND instr(display_name,char(0))=0),
    tone TEXT NOT NULL CHECK (length(trim(tone)) BETWEEN 1 AND 200 AND instr(tone,char(0))=0),
    instructions TEXT NOT NULL CHECK (length(instructions)<=4000 AND instr(instructions,char(0))=0),
    mode TEXT NOT NULL CHECK (mode IN ('manual','off')),
    updated_at INTEGER NOT NULL CHECK (updated_at>0)
);
COMMIT;
