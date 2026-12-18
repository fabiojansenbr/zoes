-- What the user pinned on a device's screen for an agent to fix (JSON of sim.Note), a number per device. host is '' for
-- this machine's.
CREATE TABLE device_notes (
	host TEXT NOT NULL,
	udid TEXT NOT NULL,
	n    INTEGER NOT NULL,
	note TEXT NOT NULL,
	PRIMARY KEY (host, udid, n)
);

-- Steps recorded on a device, to repeat there or on another (JSON of sim.Test).
CREATE TABLE device_tests (
	id   TEXT PRIMARY KEY,
	test TEXT NOT NULL
);
