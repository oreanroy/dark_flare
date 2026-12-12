package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

type Event struct {
	EventID         uint64
	Ts              time.Time
	ApplicationID   string
	ApplicationType string
	FieldsJSON      string
}

type Writer struct {
	conn driver.Conn
}

func Open(dsn string) (*Writer, error) {
	if dsn == "" {
		return nil, fmt.Errorf("CLICKHOUSE_DSN is required")
	}
	opts, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("clickhouse dsn: %w", err)
	}
	conn, err := clickhouse.Open(opts)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := conn.Ping(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	w := &Writer{conn: conn}
	if err := w.ensureSchema(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return w, nil
}

func (w *Writer) Close() error {
	if w == nil || w.conn == nil {
		return nil
	}
	return w.conn.Close()
}

func (w *Writer) ensureSchema(ctx context.Context) error {
	return w.conn.Exec(ctx, `
CREATE TABLE IF NOT EXISTS parsed_events
(
    event_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    application_type LowCardinality(String),
    fields String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, ts, event_id)`)
}

func (w *Writer) InsertEvents(ctx context.Context, events []Event) error {
	if w == nil || w.conn == nil {
		return fmt.Errorf("clickhouse writer is not configured")
	}
	if len(events) == 0 {
		return nil
	}
	batch, err := w.conn.PrepareBatch(ctx, `INSERT INTO parsed_events (event_id, ts, application_id, application_type, fields)`)
	if err != nil {
		return err
	}
	for _, e := range events {
		ts := e.Ts
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		if err := batch.Append(e.EventID, ts.UTC(), e.ApplicationID, e.ApplicationType, e.FieldsJSON); err != nil {
			return err
		}
	}
	return batch.Send()
}
