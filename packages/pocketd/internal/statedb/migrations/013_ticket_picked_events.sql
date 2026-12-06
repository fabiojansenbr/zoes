ALTER TABLE tickets ADD COLUMN picked TEXT NOT NULL DEFAULT '';

CREATE TABLE ticket_events (
    id INTEGER PRIMARY KEY,
    ticket_id TEXT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    actor TEXT NOT NULL,
    kind TEXT NOT NULL,
    value TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);

CREATE INDEX ticket_events_ticket ON ticket_events(ticket_id, id);
