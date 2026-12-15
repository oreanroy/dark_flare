-- Per-application analysis schedule and lock. Independent of sync_jobs.
-- Migrates rule_scans cursor into last_checkpoint, then drops rule_scans.

CREATE TABLE IF NOT EXISTS analyse_jobs (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL UNIQUE,
	frequency INTEGER NOT NULL DEFAULT 300,
	last_checkpoint TEXT,
	last_run_timestamp TEXT,
	locked_timestamp TEXT,
	locked_by_process_id TEXT,
	last_error TEXT,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_analyse_jobs_lock ON analyse_jobs(locked_by_process_id, locked_timestamp);

INSERT INTO analyse_jobs (id, application_id, frequency, last_checkpoint, last_run_timestamp)
SELECT lower(hex(randomblob(16))), a.id, 300,
	CASE
		WHEN rs.last_scanned_ts IS NOT NULL AND rs.last_scanned_ts != ''
			THEN json_object('ts', rs.last_scanned_ts)
		ELSE NULL
	END,
	rs.last_rule_scan_at
FROM applications a
LEFT JOIN rule_scans rs ON rs.application_id = a.id
WHERE NOT EXISTS (SELECT 1 FROM analyse_jobs WHERE application_id = a.id);

DROP TABLE IF EXISTS rule_scans;

UPDATE analyse_jobs SET frequency = 300 WHERE frequency < 300;
UPDATE analyse_jobs SET frequency = 86400 WHERE frequency > 86400;

DROP TRIGGER IF EXISTS trg_analyse_jobs_frequency_insert;
DROP TRIGGER IF EXISTS trg_analyse_jobs_frequency_update;

CREATE TRIGGER trg_analyse_jobs_frequency_insert
BEFORE INSERT ON analyse_jobs
FOR EACH ROW
WHEN NEW.frequency < 300 OR NEW.frequency > 86400
BEGIN
	SELECT RAISE(ABORT, 'frequency must be between 5 minutes and 1 day');
END;

CREATE TRIGGER trg_analyse_jobs_frequency_update
BEFORE UPDATE OF frequency ON analyse_jobs
FOR EACH ROW
WHEN NEW.frequency < 300 OR NEW.frequency > 86400
BEGIN
	SELECT RAISE(ABORT, 'frequency must be between 5 minutes and 1 day');
END;

CREATE TABLE IF NOT EXISTS security_incidents (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL,
	rule_id TEXT NOT NULL,
	rule_name TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'medium',
	kind TEXT NOT NULL DEFAULT 'match',
	source TEXT NOT NULL DEFAULT '',
	group_key TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'open',
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	finding_count INTEGER NOT NULL DEFAULT 1,
	last_evidence TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_security_incidents_app_status ON security_incidents(application_id, status, last_seen);

CREATE UNIQUE INDEX IF NOT EXISTS idx_security_incidents_open
ON security_incidents(application_id, rule_id, group_key)
WHERE status = 'open';
