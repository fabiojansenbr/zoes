-- A session a bot ran acted unasked behind the bots' guard, which went with them. Each is listed here until it has
-- been launched again, asking, and saved so. unstarted is 1 until pocketd has cancelled what the session asked for and
-- had not started, which only orchestrator.db lists.
CREATE TABLE ask_first (
	agent TEXT PRIMARY KEY,
	unstarted INTEGER NOT NULL DEFAULT 1
);
INSERT OR IGNORE INTO ask_first (agent) SELECT agent FROM bot_runs WHERE agent != '';
