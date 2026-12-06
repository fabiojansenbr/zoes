CREATE TABLE ticket_comment_files (
    id INTEGER PRIMARY KEY,
    comment_id INTEGER NOT NULL REFERENCES ticket_comments(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    data BLOB NOT NULL
);

CREATE INDEX ticket_comment_files_comment ON ticket_comment_files(comment_id, id);
