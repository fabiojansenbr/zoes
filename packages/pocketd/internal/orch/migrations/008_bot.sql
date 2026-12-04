-- The Software house role a delegated task hires, as bots.Role; empty for a task that hires no Bot.
ALTER TABLE delegations ADD COLUMN bot TEXT NOT NULL DEFAULT '';
