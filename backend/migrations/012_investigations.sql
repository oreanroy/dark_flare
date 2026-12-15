-- Named investigation cases. Findings live in ClickHouse, apart from heartbeat rows.

CREATE TABLE IF NOT EXISTS investigations (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL,
	name TEXT NOT NULL,
	from_ts TEXT NOT NULL,
	to_ts TEXT NOT NULL,
	deep INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	synced_lines INTEGER NOT NULL DEFAULT 0,
	coverage_note TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	finding_count INTEGER NOT NULL DEFAULT 0,
	incident_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE,
	UNIQUE (application_id, name)
);

CREATE INDEX IF NOT EXISTS idx_investigations_app ON investigations(application_id, created_at);

CREATE TABLE IF NOT EXISTS investigation_incidents (
	id TEXT PRIMARY KEY,
	investigation_id TEXT NOT NULL,
	application_id TEXT NOT NULL,
	name TEXT NOT NULL,
	rule_id TEXT NOT NULL,
	rule_name TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'medium',
	kind TEXT NOT NULL DEFAULT 'match',
	group_key TEXT NOT NULL DEFAULT '',
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	finding_count INTEGER NOT NULL DEFAULT 1,
	last_evidence TEXT NOT NULL DEFAULT '',
	FOREIGN KEY (investigation_id) REFERENCES investigations(id) ON DELETE CASCADE,
	UNIQUE (investigation_id, rule_id, group_key)
);

CREATE INDEX IF NOT EXISTS idx_investigation_incidents_app ON investigation_incidents(application_id, investigation_id);
