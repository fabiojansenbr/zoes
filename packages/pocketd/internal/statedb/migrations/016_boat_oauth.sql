DROP TABLE boat;

CREATE TABLE boat (
	id            INTEGER PRIMARY KEY CHECK (id = 1),
	refresh_token TEXT    NOT NULL DEFAULT '',
	access_token  TEXT    NOT NULL DEFAULT '',
	expires_at    INTEGER NOT NULL DEFAULT 0,
	scope         TEXT    NOT NULL DEFAULT '',
	account       TEXT    NOT NULL DEFAULT ''
);

INSERT INTO boat (id) VALUES (1);
