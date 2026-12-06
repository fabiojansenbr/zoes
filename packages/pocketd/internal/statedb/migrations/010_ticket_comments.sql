CREATE TABLE ticket_comments (
    id INTEGER PRIMARY KEY,
    request_id TEXT NOT NULL UNIQUE,
    ticket_id TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    author TEXT NOT NULL,
    body TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE INDEX ticket_comments_ticket ON ticket_comments(ticket_id, id);
