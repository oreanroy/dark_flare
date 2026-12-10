package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/connectors/sqlsrc"
	_ "modernc.org/sqlite"
)

func init() {
	connectors.Register("sqlite", Open)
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
		return nil, fmt.Errorf("sqlite connector: dsn is required")
	}
	db, err := sql.Open("sqlite", cfg.DSN)
	if err != nil {
		return nil, err
	}
	return sqlsrc.New("sqlite", db, cfg.Config, "?"), nil
}
