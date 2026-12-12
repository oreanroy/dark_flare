-- Per-application pull lock and schedule. One row per app once an extractor exists.

CREATE TABLE IF NOT EXISTS sync_jobs (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL UNIQUE,
	locked_timestamp TEXT,
	locked_by_process_id TEXT,
	frequency INTEGER NOT NULL DEFAULT 60,
	last_checkpoint TEXT,
	last_log_sync_at TEXT,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_sync_jobs_lock ON sync_jobs(locked_by_process_id, locked_timestamp);

INSERT INTO sync_jobs (id, application_id, frequency)
SELECT lower(hex(randomblob(16))), id, 60 FROM applications
WHERE extractor_id IS NOT NULL AND extractor_id != '';
