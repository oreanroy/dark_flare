package clickhouse

import (
	"database/sql"
	"encoding/json"
	"fmt"

	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/connectors/sqlsrc"
)

func init() {
	connectors.Register("clickhouse", Open)
}

type Config struct {
	sqlsrc.Config
}

func Open(raw json.RawMessage) (connectors.Connector, error) {
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.DSN == "" {
		return nil, fmt.Errorf("clickhouse connector: dsn is required")
	}
	db, err := sql.Open("clickhouse", cfg.DSN)
	if err != nil {
		return nil, err
	}
	return sqlsrc.New("clickhouse", db, cfg.Config, "?"), nil
}
