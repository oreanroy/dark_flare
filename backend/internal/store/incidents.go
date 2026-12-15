package store

import (
	"database/sql"
	"fmt"
	"time"
)

const (
	IncidentOpen   = "open"
	IncidentClosed = "closed"
	IncidentQuiet  = time.Hour
)

type Incident struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	RuleID        string    `json:"rule_id"`
	RuleName      string    `json:"rule_name"`
	Severity      string    `json:"severity"`
	Kind          string    `json:"kind"`
	Source        string    `json:"source"`
	GroupKey      string    `json:"group_key"`
	Status        string    `json:"status"`
	FirstSeen     time.Time `json:"first_seen"`
	LastSeen      time.Time `json:"last_seen"`
	FindingCount  int       `json:"finding_count"`
	LastEvidence  string    `json:"last_evidence"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type IncidentHit struct {
	ApplicationID string
	RuleID        string
	RuleName      string
	Severity      string
	Kind          string
	Source        string
	GroupKey      string
	Evidence      string
	Ts            time.Time
}

func (s *Store) AttachIncident(hit IncidentHit) (string, error) {
	if hit.ApplicationID == "" || hit.RuleID == "" {
		return "", fmt.Errorf("application_id and rule_id are required")
	}
	group := hit.GroupKey
	if group == "" {
		group = "_"
	}
	ts := hit.Ts.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	nowTS := now().Format(time.RFC3339)
	tsStr := ts.Format(time.RFC3339Nano)

	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRow(`
SELECT id, first_seen, last_seen, finding_count
FROM security_incidents
WHERE application_id = ? AND rule_id = ? AND group_key = ? AND status = ?
LIMIT 1`, hit.ApplicationID, hit.RuleID, group, IncidentOpen)

	var id, firstRaw, lastRaw string
	var count int
	err = row.Scan(&id, &firstRaw, &lastRaw, &count)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	if err == nil {
		firstSeen, _ := parseJobTime(firstRaw)
		lastSeen, _ := parseJobTime(lastRaw)
		gap := ts.Sub(lastSeen)
		if gap < 0 {
			gap = -gap
		}
		if gap <= IncidentQuiet {
			if ts.Before(firstSeen) || firstSeen.IsZero() {
				firstSeen = ts
			}
			if ts.After(lastSeen) {
				lastSeen = ts
			}
			if _, err := tx.Exec(`
UPDATE security_incidents
SET last_seen = ?, first_seen = ?, finding_count = ?, last_evidence = ?, severity = ?, updated_at = ?
WHERE id = ?`,
				lastSeen.Format(time.RFC3339Nano), firstSeen.Format(time.RFC3339Nano), count+1, hit.Evidence, hit.Severity, nowTS, id,
			); err != nil {
				return "", err
			}
			if err := tx.Commit(); err != nil {
				return "", err
			}
			return id, nil
		}
		if _, err := tx.Exec(`
UPDATE security_incidents SET status = ?, updated_at = ? WHERE id = ?`, IncidentClosed, nowTS, id); err != nil {
			return "", err
		}
	}

	id = newID()
	if _, err := tx.Exec(`
INSERT INTO security_incidents (
	id, application_id, rule_id, rule_name, severity, kind, source, group_key, status,
	first_seen, last_seen, finding_count, last_evidence, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		id, hit.ApplicationID, hit.RuleID, hit.RuleName, hit.Severity, hit.Kind, hit.Source, group, IncidentOpen,
		tsStr, tsStr, hit.Evidence, nowTS, nowTS,
	); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) CloseQuietIncidents(appID string, maxTs time.Time, quiet time.Duration) (int, error) {
	if quiet <= 0 {
		quiet = IncidentQuiet
	}
	maxTs = maxTs.UTC()
	if maxTs.IsZero() {
		return 0, nil
	}
	cutoff := maxTs.Add(-quiet)
	rows, err := s.db.Query(`
SELECT id, last_seen FROM security_incidents
WHERE application_id = ? AND status = ?`, appID, IncidentOpen)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id, lastRaw string
		if err := rows.Scan(&id, &lastRaw); err != nil {
			return 0, err
		}
		last, err := parseJobTime(lastRaw)
		if err != nil {
			continue
		}
		if last.Before(cutoff) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	nowTS := now().Format(time.RFC3339)
	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE security_incidents SET status = ?, updated_at = ? WHERE id = ?`, IncidentClosed, nowTS, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func (s *Store) ListIncidents(appID, status string) ([]Incident, error) {
	q := `
SELECT id, application_id, rule_id, rule_name, severity, kind, source, group_key, status,
	first_seen, last_seen, finding_count, last_evidence, created_at, updated_at
FROM security_incidents WHERE application_id = ?`
	args := []any{appID}
	if status != "" && status != "all" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY last_seen DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		inc, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	if out == nil {
		out = []Incident{}
	}
	return out, rows.Err()
}

func (s *Store) GetIncident(id string) (Incident, error) {
	row := s.db.QueryRow(`
SELECT id, application_id, rule_id, rule_name, severity, kind, source, group_key, status,
	first_seen, last_seen, finding_count, last_evidence, created_at, updated_at
FROM security_incidents WHERE id = ?`, id)
	return scanIncident(row)
}

func scanIncident(row scanner) (Incident, error) {
	var inc Incident
	var first, last, created, updated string
	if err := row.Scan(
		&inc.ID, &inc.ApplicationID, &inc.RuleID, &inc.RuleName, &inc.Severity, &inc.Kind, &inc.Source,
		&inc.GroupKey, &inc.Status, &first, &last, &inc.FindingCount, &inc.LastEvidence, &created, &updated,
	); err != nil {
		return Incident{}, err
	}
	inc.FirstSeen, _ = parseJobTime(first)
	inc.LastSeen, _ = parseJobTime(last)
	inc.CreatedAt, _ = parseJobTime(created)
	inc.UpdatedAt, _ = parseJobTime(updated)
	return inc, nil
}
