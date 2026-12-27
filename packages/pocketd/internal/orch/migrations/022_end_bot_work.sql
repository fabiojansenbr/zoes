-- Bots are gone. A worker a bot queued until its owner said Start would now start unasked, and a hand-off has no
-- Home chat to run in, so both end here, with the messages and the hand-off starts bots left waiting. What another
-- session sent a paused bot ends too: the pause held it back, and now the chat's next turn would let it out unasked.
UPDATE delegations SET status = 'cancelled', delivery = 'disposed', settled_at = strftime('%s', 'now') * 1000
WHERE status IN ('queued', 'starting', 'working') AND (isolation = 'home' OR awaits_start != 0);
-- A hand-off keeps its result but lets go of the Home chat that answered it. That chat is its owner's alone now, and
-- what it is told next is no follow-up of the hand-off for the session that made it.
UPDATE delegations SET child_id = '' WHERE isolation = 'home';
UPDATE queue SET state = 'cancelled' WHERE origin IN ('handoff', 'ticket') AND state IN ('pending', 'sending', 'held');
UPDATE queue SET state = 'cancelled'
WHERE state = 'held' AND sender != '' AND CASE WHEN json_valid(refs) THEN EXISTS (SELECT 1 FROM json_each(refs) WHERE value = 'paused') END;
UPDATE outbox SET state = 'failed', last_error = 'bots were removed' WHERE state IN ('pending', 'running')
AND (kind = 'handoff.home' OR kind = 'turn.start' AND json_extract(payload, '$.origin') IN ('handoff', 'ticket'));
