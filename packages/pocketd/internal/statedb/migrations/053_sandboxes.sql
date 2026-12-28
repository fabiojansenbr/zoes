-- Boat machines were made by hand; Zoes makes a sandbox's itself. They stay in the user's Boat account.
DELETE FROM hosts WHERE boat != '';
ALTER TABLE hosts DROP COLUMN boat;
DROP TABLE boat;

ALTER TABLE hosts ADD COLUMN sandbox_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN sandbox_id TEXT NOT NULL DEFAULT '';

CREATE TABLE sandbox_account (
	id           INTEGER PRIMARY KEY CHECK (id = 1),
	api_key      TEXT    NOT NULL DEFAULT '',
	org          TEXT    NOT NULL DEFAULT '',
	claude_token TEXT    NOT NULL DEFAULT '',
	github_token TEXT    NOT NULL DEFAULT '',
	github_user  TEXT    NOT NULL DEFAULT '',
	vcpus        INTEGER NOT NULL DEFAULT 0,
	mem_mib      INTEGER NOT NULL DEFAULT 0
);

INSERT INTO sandbox_account (id) VALUES (1);

CREATE TABLE sandboxes (
	id    TEXT PRIMARY KEY,
	saved TEXT NOT NULL
);

CREATE TABLE sandbox_machines (
	id    TEXT PRIMARY KEY,
	saved TEXT NOT NULL
);
