ALTER TABLE ticket_comment_files ADD COLUMN storage_key TEXT NOT NULL DEFAULT '';
ALTER TABLE ticket_comment_files ADD COLUMN size_bytes INTEGER NOT NULL DEFAULT 0;
