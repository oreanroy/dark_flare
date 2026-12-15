package register

import (
	_ "github.com/darkflare/backend/connectors/clickhouse"
	_ "github.com/darkflare/backend/connectors/file"
	_ "github.com/darkflare/backend/connectors/grafana"
	_ "github.com/darkflare/backend/connectors/kafka"
	_ "github.com/darkflare/backend/connectors/mcp"
	_ "github.com/darkflare/backend/connectors/postgres"
	_ "github.com/darkflare/backend/connectors/sqlite"
)
