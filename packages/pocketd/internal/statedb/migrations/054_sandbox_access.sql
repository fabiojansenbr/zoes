-- A task on a sandbox gets its caller's access, so the ceiling there is full. 'upgrade' marks a policy the user never set.
DROP TRIGGER hosts_policy_added;
CREATE TRIGGER hosts_policy_added AFTER INSERT ON hosts BEGIN
    INSERT OR IGNORE INTO machine_policy(machine_id, highest_access) VALUES (NEW.id, CASE NEW.sandbox_id WHEN '' THEN 'ask' ELSE 'full' END);
END;

UPDATE machine_policy SET highest_access = 'full'
WHERE allowed_by = 'upgrade' AND machine_id IN (SELECT id FROM hosts WHERE sandbox_id != '');
