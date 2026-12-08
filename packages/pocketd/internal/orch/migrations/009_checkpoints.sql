-- Each chat turn's checkpoints: what the work tree held when its prompt went out (start) and when the turn ended
-- (end), as commits under refs/anywhere/checkpoints in the repo at git_dir. item_seq is the user item whose prompt
-- started the turn. point is where the provider's own conversation stood before that prompt, for a rewind.
CREATE TABLE checkpoints (
	session_id TEXT NOT NULL,
	item_seq INTEGER NOT NULL,
	top TEXT NOT NULL,
	git_dir TEXT NOT NULL,
	start_sha TEXT NOT NULL,
	end_sha TEXT NOT NULL DEFAULT '',
	head TEXT NOT NULL DEFAULT '',
	branch TEXT NOT NULL DEFAULT '',
	point TEXT NOT NULL DEFAULT '',
	files INTEGER NOT NULL DEFAULT 0,
	added INTEGER NOT NULL DEFAULT 0,
	removed INTEGER NOT NULL DEFAULT 0,
	paths TEXT NOT NULL DEFAULT '[]',
	skipped TEXT NOT NULL DEFAULT '[]',
	status TEXT NOT NULL,
	at INTEGER NOT NULL,
	PRIMARY KEY (session_id, item_seq)
);
