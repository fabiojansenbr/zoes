CREATE TABLE cloud (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    api_url TEXT NOT NULL DEFAULT '',
    device_id TEXT NOT NULL DEFAULT '',
    refresh_token TEXT NOT NULL DEFAULT '',
    machine_key BLOB,
    reported_addresses TEXT NOT NULL DEFAULT '[]',
    reported_fingerprint TEXT NOT NULL DEFAULT '',
    reported_at INTEGER NOT NULL DEFAULT 0
);
