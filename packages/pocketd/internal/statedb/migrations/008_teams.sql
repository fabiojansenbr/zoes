-- A Team: Bots working for one project. pm and terminal are its PM's current session, empty while the first starts.
CREATE TABLE teams (
	id         TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL CHECK (kind IN ('software-house')),
	pm         TEXT NOT NULL DEFAULT '',
	terminal   TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	position   INTEGER NOT NULL
);

CREATE INDEX teams_project ON teams (project_id);
