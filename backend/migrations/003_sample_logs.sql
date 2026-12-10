-- Latest pulled sample for an application. Re-sample replaces the row; reset deletes it.

CREATE TABLE IF NOT EXISTS sample_logs (
	application_id TEXT PRIMARY KEY,
	lines TEXT NOT NULL DEFAULT '[]',
	line_count INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);
