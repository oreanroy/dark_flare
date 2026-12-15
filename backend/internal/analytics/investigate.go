package analytics

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type InvestigationFinding struct {
	Finding
	InvestigationID   string
	InvestigationName string
}

type Payload struct {
	InvestigationID   string
	InvestigationName string
	EventID           uint64
	Ts                time.Time
	ApplicationID     string
	RequestMasked     string
	ResponseMasked    string
	RequestTruncated  bool
	ResponseTruncated bool
}

func (w *Writer) WindowSpan(ctx context.Context, appID string, from, to time.Time) (time.Time, time.Time, uint64, error) {
	if w == nil || w.conn == nil {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("clickhouse writer is not configured")
	}
	row := w.conn.QueryRow(ctx, `
SELECT min(ts), max(ts), count()
FROM parsed_events
WHERE application_id = ? AND ts >= ? AND ts < ?`, appID, from.UTC(), to.UTC())
	var min, max time.Time
	var n uint64
	if err := row.Scan(&min, &max, &n); err != nil {
		return time.Time{}, time.Time{}, 0, err
	}
	if n == 0 {
		return time.Time{}, time.Time{}, 0, nil
	}
	return min.UTC(), max.UTC(), n, nil
}

func (w *Writer) InsertInvestigationFindings(ctx context.Context, findings []InvestigationFinding) error {
	if w == nil || w.conn == nil {
		return fmt.Errorf("clickhouse writer is not configured")
	}
	if len(findings) == 0 {
		return nil
	}
	batch, err := w.conn.PrepareBatch(ctx, `
INSERT INTO investigation_findings (
	finding_id, ts, application_id, investigation_id, investigation_name,
	rule_id, rule_name, severity, source, kind, event_id, group_key, incident_id, evidence
)`)
	if err != nil {
		return err
	}
	for _, f := range findings {
		ts := f.Ts
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		if err := batch.Append(
			f.FindingID, ts.UTC(), f.ApplicationID, f.InvestigationID, f.InvestigationName,
			f.RuleID, f.RuleName, f.Severity, f.Source, f.Kind, f.EventID, f.GroupKey, f.IncidentID, f.Evidence,
		); err != nil {
			return err
		}
	}
	return batch.Send()
}

func (w *Writer) InsertPayloads(ctx context.Context, payloads []Payload) error {
	if w == nil || w.conn == nil {
		return fmt.Errorf("clickhouse writer is not configured")
	}
	if len(payloads) == 0 {
		return nil
	}
	batch, err := w.conn.PrepareBatch(ctx, `
INSERT INTO event_payloads (
	investigation_id, investigation_name, event_id, ts, application_id,
	request_masked, response_masked, request_truncated, response_truncated
)`)
	if err != nil {
		return err
	}
	for _, p := range payloads {
		ts := p.Ts
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		reqFlag, respFlag := uint8(0), uint8(0)
		if p.RequestTruncated {
			reqFlag = 1
		}
		if p.ResponseTruncated {
			respFlag = 1
		}
		if err := batch.Append(
			p.InvestigationID, p.InvestigationName, p.EventID, ts.UTC(), p.ApplicationID,
			p.RequestMasked, p.ResponseMasked, reqFlag, respFlag,
		); err != nil {
			return err
		}
	}
	return batch.Send()
}

func (w *Writer) ListInvestigationFindings(ctx context.Context, appID, investigationID string, limit int) ([]InvestigationFinding, error) {
	if w == nil || w.conn == nil {
		return nil, fmt.Errorf("clickhouse writer is not configured")
	}
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := w.conn.Query(ctx, `
SELECT finding_id, ts, application_id, rule_id, rule_name, severity, source, kind, event_id, group_key, incident_id, evidence, investigation_id, investigation_name
FROM investigation_findings
WHERE application_id = ? AND investigation_id = ?
ORDER BY ts DESC
LIMIT ?`, appID, investigationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InvestigationFinding{}
	for rows.Next() {
		var f InvestigationFinding
		if err := rows.Scan(
			&f.FindingID, &f.Ts, &f.ApplicationID, &f.RuleID, &f.RuleName, &f.Severity, &f.Source, &f.Kind,
			&f.EventID, &f.GroupKey, &f.IncidentID, &f.Evidence, &f.InvestigationID, &f.InvestigationName,
		); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (w *Writer) ListPayloads(ctx context.Context, appID, investigationID string) ([]Payload, error) {
	if w == nil || w.conn == nil {
		return nil, fmt.Errorf("clickhouse writer is not configured")
	}
	rows, err := w.conn.Query(ctx, `
SELECT investigation_id, investigation_name, event_id, ts, application_id, request_masked, response_masked, request_truncated, response_truncated
FROM event_payloads
WHERE application_id = ? AND investigation_id = ?
ORDER BY ts
LIMIT 500`, appID, investigationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Payload{}
	for rows.Next() {
		var p Payload
		var reqFlag, respFlag uint8
		if err := rows.Scan(
			&p.InvestigationID, &p.InvestigationName, &p.EventID, &p.Ts, &p.ApplicationID,
			&p.RequestMasked, &p.ResponseMasked, &reqFlag, &respFlag,
		); err != nil {
			return nil, err
		}
		p.RequestTruncated = reqFlag == 1
		p.ResponseTruncated = respFlag == 1
		out = append(out, p)
	}
	return out, rows.Err()
}

func (w *Writer) DeleteInvestigation(ctx context.Context, appID, investigationID string) error {
	if w == nil || w.conn == nil {
		return fmt.Errorf("clickhouse writer is not configured")
	}
	appID = strings.ReplaceAll(appID, "'", "")
	investigationID = strings.ReplaceAll(investigationID, "'", "")
	findings := fmt.Sprintf(
		`ALTER TABLE investigation_findings DELETE WHERE application_id = '%s' AND investigation_id = '%s'`,
		appID, investigationID,
	)
	if err := w.conn.Exec(ctx, findings); err != nil {
		return err
	}
	payloads := fmt.Sprintf(
		`ALTER TABLE event_payloads DELETE WHERE application_id = '%s' AND investigation_id = '%s'`,
		appID, investigationID,
	)
	return w.conn.Exec(ctx, payloads)
}
