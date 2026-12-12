package sqlsrc

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/darkflare/backend/connectors"
)

type Config struct {
	DSN        string `json:"dsn"`
	Table      string `json:"table"`
	TSColumn   string `json:"ts_column"`
	LineColumn string `json:"line_column"`
	Query      string `json:"query"`
}

type Store struct {
	kind        string
	db          *sql.DB
	query       string
	placeholder string
}

func New(kind string, db *sql.DB, cfg Config, placeholder string) *Store {
	if cfg.Table == "" {
		cfg.Table = "logs"
	}
	if cfg.TSColumn == "" {
		cfg.TSColumn = "ts"
	}
	if cfg.LineColumn == "" {
		cfg.LineColumn = "line"
	}
	q := strings.TrimSpace(cfg.Query)
	if q == "" {
		q = fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s >= %s AND %s < %s ORDER BY %s",
			cfg.TSColumn, cfg.LineColumn, cfg.Table, cfg.TSColumn, ph(placeholder, 1),
			cfg.TSColumn, ph(placeholder, 2), cfg.TSColumn)
	}
	return &Store{kind: kind, db: db, query: q, placeholder: placeholder}
}

func ph(style string, n int) string {
	if style == "$" {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s *Store) Kind() string { return s.kind }

func (s *Store) Read(ctx context.Context, window connectors.Window) ([]connectors.Record, error) {
	from := window.From
	to := window.To
	if from.IsZero() {
		from = time.Unix(0, 0).UTC()
	}
	if to.IsZero() {
		to = time.Now().UTC().Add(time.Hour)
	}
	rows, err := s.db.QueryContext(ctx, s.query, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []connectors.Record
	for rows.Next() {
		if window.Capped(len(out)) {
			break
		}
		var ts time.Time
		var line string
		if err := rows.Scan(&ts, &line); err != nil {
			return nil, err
		}
		rec := connectors.Record{
			Timestamp: ts,
			Line:      line,
			Source:    s.kind,
		}
		if !window.Accept(rec) {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}
