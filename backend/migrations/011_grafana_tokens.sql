CREATE TABLE IF NOT EXISTS grafana_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	grafana_url TEXT NOT NULL DEFAULT '',
	mcp_url TEXT NOT NULL DEFAULT '',
	token TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_grafana_tokens_name ON grafana_tokens(name);
