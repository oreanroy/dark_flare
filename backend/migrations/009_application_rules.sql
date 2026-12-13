-- Extra per-application detection rules (LLM / custom).
-- Base anomaly rules live in application code (anomaly_rules), not here.

CREATE TABLE IF NOT EXISTS application_rules (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'medium',
	kind TEXT NOT NULL DEFAULT 'match',
	framework TEXT NOT NULL DEFAULT '',
	framework_id TEXT NOT NULL DEFAULT '',
	spec TEXT NOT NULL DEFAULT '{}',
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE,
	UNIQUE (application_id, name)
);

CREATE INDEX IF NOT EXISTS idx_application_rules_app ON application_rules(application_id);

CREATE TABLE IF NOT EXISTS rule_scans (
	application_id TEXT PRIMARY KEY,
	last_rule_scan_at TEXT,
	last_scanned_ts TEXT,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);
