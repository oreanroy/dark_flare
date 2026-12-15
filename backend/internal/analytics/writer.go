package analytics

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/cespare/xxhash/v2"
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
	if err := w.conn.Exec(ctx, `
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
ORDER BY (application_id, ts, event_id)`); err != nil {
		return err
	}
	if err := w.conn.Exec(ctx, `
CREATE TABLE IF NOT EXISTS security_findings
(
    finding_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    rule_id String,
    rule_name String,
    severity LowCardinality(String),
    source LowCardinality(String),
    kind LowCardinality(String),
    event_id UInt64,
    group_key String DEFAULT '',
    incident_id String DEFAULT '',
    evidence String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, ts, finding_id)`); err != nil {
		return err
	}
	_ = w.conn.Exec(ctx, `ALTER TABLE security_findings ADD COLUMN IF NOT EXISTS group_key String DEFAULT ''`)
	_ = w.conn.Exec(ctx, `ALTER TABLE security_findings ADD COLUMN IF NOT EXISTS incident_id String DEFAULT ''`)
	if err := w.conn.Exec(ctx, `
CREATE TABLE IF NOT EXISTS investigation_findings
(
    finding_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    investigation_id String,
    investigation_name String,
    rule_id String,
    rule_name String,
    severity LowCardinality(String),
    source LowCardinality(String),
    kind LowCardinality(String),
    event_id UInt64,
    group_key String DEFAULT '',
    incident_id String DEFAULT '',
    evidence String
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(ts)
ORDER BY (application_id, investigation_id, finding_id)`); err != nil {
		return err
	}
	if err := w.conn.Exec(ctx, `
CREATE TABLE IF NOT EXISTS event_payloads
(
    investigation_id String,
    investigation_name String,
    event_id UInt64,
    ts DateTime64(3),
    application_id LowCardinality(String),
    request_masked String,
    response_masked String,
    request_truncated UInt8,
    response_truncated UInt8
)
ENGINE = ReplacingMergeTree
ORDER BY (application_id, investigation_id, event_id)`); err != nil {
		return err
	}
	return nil
}

type Finding struct {
	FindingID     uint64
	Ts            time.Time
	ApplicationID string
	RuleID        string
	RuleName      string
	Severity      string
	Source        string
	Kind          string
	EventID       uint64
	GroupKey      string
	IncidentID    string
	Evidence      string
}

func FindingID(appID, ruleID string, eventID uint64, extra string) uint64 {
	h := xxhash.New()
	_, _ = h.WriteString(appID)
	_, _ = h.WriteString("\n")
	_, _ = h.WriteString(ruleID)
	_, _ = h.WriteString("\n")
	_, _ = h.WriteString(fmt.Sprint(eventID))
	_, _ = h.WriteString("\n")
	_, _ = h.WriteString(extra)
	return h.Sum64()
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

func (w *Writer) InsertFindings(ctx context.Context, findings []Finding) error {
	if w == nil || w.conn == nil {
		return fmt.Errorf("clickhouse writer is not configured")
	}
	if len(findings) == 0 {
		return nil
	}
	batch, err := w.conn.PrepareBatch(ctx, `INSERT INTO security_findings (finding_id, ts, application_id, rule_id, rule_name, severity, source, kind, event_id, group_key, incident_id, evidence)`)
	if err != nil {
		return err
	}
	for _, f := range findings {
		ts := f.Ts
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		if err := batch.Append(f.FindingID, ts.UTC(), f.ApplicationID, f.RuleID, f.RuleName, f.Severity, f.Source, f.Kind, f.EventID, f.GroupKey, f.IncidentID, f.Evidence); err != nil {
			return err
		}
	}
	return batch.Send()
}

func (w *Writer) EventRange(ctx context.Context, appID string) (from, to time.Time, n uint64, err error) {
	if w == nil || w.conn == nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("clickhouse writer is not configured")
	}
	row := w.conn.QueryRow(ctx, `
SELECT min(ts), max(ts), count()
FROM parsed_events
WHERE application_id = ?`, appID)
	if err := row.Scan(&from, &to, &n); err != nil {
		return time.Time{}, time.Time{}, 0, err
	}
	return from, to, n, nil
}

func (w *Writer) Query(ctx context.Context, query string, args ...any) (driver.Rows, error) {
	if w == nil || w.conn == nil {
		return nil, fmt.Errorf("clickhouse writer is not configured")
	}
	return w.conn.Query(ctx, query, args...)
}

func (w *Writer) ListFindings(ctx context.Context, appID, incidentID string, limit int) ([]Finding, error) {
	if w == nil || w.conn == nil {
		return nil, fmt.Errorf("clickhouse writer is not configured")
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `
SELECT finding_id, ts, application_id, rule_id, rule_name, severity, source, kind, event_id, group_key, incident_id, evidence
FROM security_findings
WHERE application_id = ?`
	args := []any{appID}
	if incidentID != "" {
		q += ` AND incident_id = ?`
		args = append(args, incidentID)
	}
	q += `
ORDER BY ts DESC
LIMIT ?`
	args = append(args, limit)
	rows, err := w.conn.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Finding
	for rows.Next() {
		var f Finding
		if err := rows.Scan(&f.FindingID, &f.Ts, &f.ApplicationID, &f.RuleID, &f.RuleName, &f.Severity, &f.Source, &f.Kind, &f.EventID, &f.GroupKey, &f.IncidentID, &f.Evidence); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
