-- Extractor maps parser captures onto metadata schema fields.

CREATE TABLE IF NOT EXISTS extractors (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL,
	parser_id TEXT,
	extractor_code TEXT NOT NULL DEFAULT '',
	mapping TEXT NOT NULL DEFAULT '{}',
	success_rate REAL NOT NULL DEFAULT 0,
	source TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_extractors_application_id ON extractors(application_id);

ALTER TABLE applications ADD COLUMN extractor_id TEXT;
