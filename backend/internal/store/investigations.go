package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	InvestigationRunning  = "running"
	InvestigationComplete = "complete"
	InvestigationFailed   = "failed"
	maxInvestigation      = 7 * 24 * time.Hour
)

var (
	ErrInvestigationInput   = errors.New("invalid investigation")
	ErrInvestigationName    = errors.New("an investigation with that name already exists")
	ErrInvestigationRunning = errors.New("investigation is still running")
)

type Investigation struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	Name          string    `json:"name"`
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	Deep          bool      `json:"deep"`
	Status        string    `json:"status"`
	SyncedLines   int       `json:"synced_lines"`
	CoverageNote  string    `json:"coverage_note"`
	Note          string    `json:"note"`
	Error         string    `json:"error,omitempty"`
	FindingCount  int       `json:"finding_count"`
	IncidentCount int       `json:"incident_count"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type InvestigationDone struct {
	SyncedLines   int
	CoverageNote  string
	Note          string
	FindingCount  int
	IncidentCount int
}

type InvestigationIncident struct {
	ID              string    `json:"id"`
	InvestigationID string    `json:"investigation_id"`
	ApplicationID   string    `json:"application_id"`
	Name            string    `json:"name"`
	RuleID          string    `json:"rule_id"`
	RuleName        string    `json:"rule_name"`
	Severity        string    `json:"severity"`
	Kind            string    `json:"kind"`
	GroupKey        string    `json:"group_key"`
	FirstSeen       time.Time `json:"first_seen"`
	LastSeen        time.Time `json:"last_seen"`
	FindingCount    int       `json:"finding_count"`
	LastEvidence    string    `json:"last_evidence"`
}

type InvestigationHit struct {
	InvestigationID string
	Name            string
	ApplicationID   string
	RuleID          string
	RuleName        string
	Severity        string
	Kind            string
	GroupKey        string
	Evidence        string
	Ts              time.Time
}

func (s *Store) CreateInvestigation(inv Investigation) (Investigation, error) {
	name := strings.TrimSpace(inv.Name)
	if inv.ApplicationID == "" || name == "" || !inv.To.After(inv.From) {
		return Investigation{}, fmt.Errorf("%w", ErrInvestigationInput)
	}
	if inv.To.Sub(inv.From) > maxInvestigation {
		return Investigation{}, fmt.Errorf("%w: range longer than 7 days", ErrInvestigationInput)
	}
	nowTS := now()
	inv.ID = newID()
	inv.Name = name
	inv.From = inv.From.UTC()
	inv.To = inv.To.UTC()
	inv.Status = InvestigationRunning
	inv.CreatedAt = nowTS
	inv.UpdatedAt = nowTS
	deep := 0
	if inv.Deep {
		deep = 1
	}
	_, err := s.db.Exec(`
INSERT INTO investigations (
	id, application_id, name, from_ts, to_ts, deep, status,
	synced_lines, coverage_note, note, error, finding_count, incident_count, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, 0, '', '', '', 0, 0, ?, ?)`,
		inv.ID, inv.ApplicationID, inv.Name,
		inv.From.Format(time.RFC3339Nano), inv.To.Format(time.RFC3339Nano), deep, inv.Status,
		nowTS.Format(time.RFC3339), nowTS.Format(time.RFC3339),
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Investigation{}, ErrInvestigationName
		}
		return Investigation{}, err
	}
	return inv, nil
}

func (s *Store) GetInvestigation(appID, id string) (Investigation, error) {
	row := s.db.QueryRow(`
SELECT id, application_id, name, from_ts, to_ts, deep, status, synced_lines, coverage_note, note, error,
	finding_count, incident_count, created_at, updated_at
FROM investigations WHERE application_id = ? AND id = ?`, appID, id)
	return scanInvestigation(row)
}

func (s *Store) ListInvestigations(appID string) ([]Investigation, error) {
	rows, err := s.db.Query(`
SELECT id, application_id, name, from_ts, to_ts, deep, status, synced_lines, coverage_note, note, error,
	finding_count, incident_count, created_at, updated_at
FROM investigations WHERE application_id = ?
ORDER BY created_at DESC`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Investigation{}
	for rows.Next() {
		inv, err := scanInvestigation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (s *Store) CompleteInvestigation(id string, done InvestigationDone) error {
	_, err := s.db.Exec(`
UPDATE investigations
SET status = ?, synced_lines = ?, coverage_note = ?, note = ?, error = '',
	finding_count = ?, incident_count = ?, updated_at = ?
WHERE id = ?`,
		InvestigationComplete, done.SyncedLines, done.CoverageNote, done.Note,
		done.FindingCount, done.IncidentCount, now().Format(time.RFC3339), id,
	)
	return err
}

func (s *Store) FailInvestigation(id, message string) error {
	_, err := s.db.Exec(`
UPDATE investigations SET status = ?, error = ?, updated_at = ? WHERE id = ? AND status = ?`,
		InvestigationFailed, message, now().Format(time.RFC3339), id, InvestigationRunning,
	)
	return err
}

func (s *Store) DeleteInvestigation(appID, id string) error {
	inv, err := s.GetInvestigation(appID, id)
	if err != nil {
		return err
	}
	if inv.Status == InvestigationRunning {
		return ErrInvestigationRunning
	}
	_, err = s.db.Exec(`DELETE FROM investigations WHERE application_id = ? AND id = ?`, appID, id)
	return err
}

func (s *Store) AttachInvestigationIncident(hit InvestigationHit) (string, error) {
	if hit.InvestigationID == "" || hit.ApplicationID == "" || hit.RuleID == "" {
		return "", fmt.Errorf("investigation, application, and rule are required")
	}
	group := hit.GroupKey
	if group == "" {
		group = "_"
	}
	ts := hit.Ts.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	tsStr := ts.Format(time.RFC3339Nano)
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRow(`
SELECT id, first_seen, last_seen, finding_count
FROM investigation_incidents
WHERE investigation_id = ? AND rule_id = ? AND group_key = ?`, hit.InvestigationID, hit.RuleID, group)
	var id, firstRaw, lastRaw string
	var count int
	err = row.Scan(&id, &firstRaw, &lastRaw, &count)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	if err == nil {
		firstSeen, _ := parseJobTime(firstRaw)
		lastSeen, _ := parseJobTime(lastRaw)
		if ts.Before(firstSeen) || firstSeen.IsZero() {
			firstSeen = ts
		}
		if ts.After(lastSeen) {
			lastSeen = ts
		}
		if _, err := tx.Exec(`
UPDATE investigation_incidents
SET last_seen = ?, first_seen = ?, finding_count = ?, last_evidence = ?, severity = ?, name = ?
WHERE id = ?`,
			lastSeen.Format(time.RFC3339Nano), firstSeen.Format(time.RFC3339Nano), count+1, hit.Evidence, hit.Severity, hit.Name, id,
		); err != nil {
			return "", err
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return id, nil
	}
	id = newID()
	if _, err := tx.Exec(`
INSERT INTO investigation_incidents (
	id, investigation_id, application_id, name, rule_id, rule_name, severity, kind, group_key,
	first_seen, last_seen, finding_count, last_evidence
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		id, hit.InvestigationID, hit.ApplicationID, hit.Name, hit.RuleID, hit.RuleName, hit.Severity, hit.Kind, group,
		tsStr, tsStr, hit.Evidence,
	); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) ListInvestigationIncidents(investigationID string) ([]InvestigationIncident, error) {
	rows, err := s.db.Query(`
SELECT id, investigation_id, application_id, name, rule_id, rule_name, severity, kind, group_key,
	first_seen, last_seen, finding_count, last_evidence
FROM investigation_incidents WHERE investigation_id = ?
ORDER BY last_seen DESC`, investigationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InvestigationIncident{}
	for rows.Next() {
		var inc InvestigationIncident
		var firstRaw, lastRaw string
		if err := rows.Scan(
			&inc.ID, &inc.InvestigationID, &inc.ApplicationID, &inc.Name, &inc.RuleID, &inc.RuleName,
			&inc.Severity, &inc.Kind, &inc.GroupKey, &firstRaw, &lastRaw, &inc.FindingCount, &inc.LastEvidence,
		); err != nil {
			return nil, err
		}
		inc.FirstSeen, _ = parseJobTime(firstRaw)
		inc.LastSeen, _ = parseJobTime(lastRaw)
		out = append(out, inc)
	}
	return out, rows.Err()
}

type investigationScanner interface {
	Scan(dest ...any) error
}

func scanInvestigation(row investigationScanner) (Investigation, error) {
	var inv Investigation
	var fromRaw, toRaw, createdRaw, updatedRaw string
	var deep int
	if err := row.Scan(
		&inv.ID, &inv.ApplicationID, &inv.Name, &fromRaw, &toRaw, &deep, &inv.Status,
		&inv.SyncedLines, &inv.CoverageNote, &inv.Note, &inv.Error,
		&inv.FindingCount, &inv.IncidentCount, &createdRaw, &updatedRaw,
	); err != nil {
		return Investigation{}, err
	}
	inv.Deep = deep == 1
	inv.From, _ = parseJobTime(fromRaw)
	inv.To, _ = parseJobTime(toRaw)
	inv.CreatedAt, _ = parseJobTime(createdRaw)
	inv.UpdatedAt, _ = parseJobTime(updatedRaw)
	return inv, nil
}
