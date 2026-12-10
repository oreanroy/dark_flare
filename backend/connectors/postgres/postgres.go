package postgres

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/connectors/sqlsrc"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func init() {
	connectors.Register("postgres", Open)
	connectors.Register("postgresql", Open)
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
		return nil, fmt.Errorf("postgres connector: dsn is required")
	}
	db, err := sql.Open("pgx", cfg.DSN)
	if err != nil {
		return nil, err
	}
	return sqlsrc.New("postgres", db, cfg.Config, "$"), nil
}
