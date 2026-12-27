-- Bots are gone. An automation that ran as a bot would now start plain sessions on the bot's schedule, so it is
-- paused, and a run held while its bot was paused will never start.
UPDATE automations SET enabled = 0 WHERE bot_id != '';
UPDATE runs SET status = 'skipped' WHERE status = 'held';
