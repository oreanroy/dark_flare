-- Control-plane schema from README LLD tables.

CREATE TABLE IF NOT EXISTS applications (
	id TEXT PRIMARY KEY,
	type TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	active_parser_id TEXT,
	active_grammar_id TEXT,
	connector_id TEXT,
	metadata_schema_id TEXT,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS grammars (
	id TEXT PRIMARY KEY,
	grammar TEXT NOT NULL DEFAULT '',
	application_id TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS parsers (
	id TEXT PRIMARY KEY,
	grammar_id TEXT NOT NULL,
	parser TEXT NOT NULL DEFAULT '',
	application_id TEXT NOT NULL,
	success_rate REAL NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (grammar_id) REFERENCES grammars(id) ON DELETE CASCADE,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS metadata_schemas (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL,
	fields TEXT NOT NULL DEFAULT '[]',
	application_type TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS connectors (
	id TEXT PRIMARY KEY,
	application_id TEXT NOT NULL,
	log_source TEXT NOT NULL DEFAULT '',
	user_name TEXT NOT NULL DEFAULT '',
	password TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY (application_id) REFERENCES applications(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS parser_runs (
	id TEXT PRIMARY KEY,
	parser_id TEXT NOT NULL,
	sampled_log_lines TEXT NOT NULL DEFAULT '',
	success REAL NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	FOREIGN KEY (parser_id) REFERENCES parsers(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_grammars_application_id ON grammars(application_id);
CREATE INDEX IF NOT EXISTS idx_parsers_application_id ON parsers(application_id);
CREATE INDEX IF NOT EXISTS idx_parsers_grammar_id ON parsers(grammar_id);
CREATE INDEX IF NOT EXISTS idx_metadata_schemas_application_id ON metadata_schemas(application_id);
CREATE INDEX IF NOT EXISTS idx_connectors_application_id ON connectors(application_id);
CREATE INDEX IF NOT EXISTS idx_parser_runs_parser_id ON parser_runs(parser_id);
