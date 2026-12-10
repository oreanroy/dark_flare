package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// SampleSet is the latest log sample stored for an application.
type SampleSet struct {
	ApplicationID string    `json:"application_id"`
	Lines         []string  `json:"lines"`
	LineCount     int       `json:"line_count"`
	CreatedAt     time.Time `json:"created_at,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

// SaveSample replaces the stored sample for an application.
func (s *Store) SaveSample(appID string, lines []string) (SampleSet, error) {
	if _, err := s.GetApplication(appID); err != nil {
		return SampleSet{}, err
	}
	if lines == nil {
		lines = []string{}
	}
	raw, err := json.Marshal(lines)
	if err != nil {
		return SampleSet{}, err
	}
	t := now()
	_, err = s.db.Exec(`
INSERT INTO sample_logs (application_id, lines, line_count, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(application_id) DO UPDATE SET
	lines = excluded.lines,
	line_count = excluded.line_count,
	updated_at = excluded.updated_at`,
		appID, string(raw), len(lines), t.Format(time.RFC3339), t.Format(time.RFC3339),
	)
	if err != nil {
		return SampleSet{}, err
	}
	return s.GetSample(appID)
}

// GetSample returns the stored sample. A missing row is an empty set.
func (s *Store) GetSample(appID string) (SampleSet, error) {
	if _, err := s.GetApplication(appID); err != nil {
		return SampleSet{}, err
	}
	var linesRaw, created, updated string
	var n int
	err := s.db.QueryRow(`
SELECT lines, line_count, created_at, updated_at FROM sample_logs WHERE application_id = ?`, appID).
		Scan(&linesRaw, &n, &created, &updated)
	if err == sql.ErrNoRows {
		return SampleSet{ApplicationID: appID, Lines: []string{}}, nil
	}
	if err != nil {
		return SampleSet{}, err
	}
	lines, err := decodeLines(linesRaw)
	if err != nil {
		return SampleSet{}, err
	}
	out := SampleSet{ApplicationID: appID, Lines: lines, LineCount: n}
	out.CreatedAt, _ = time.Parse(time.RFC3339, created)
	out.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return out, nil
}

// ResetSample deletes the stored sample. The application must exist.
func (s *Store) ResetSample(appID string) (SampleSet, error) {
	if _, err := s.GetApplication(appID); err != nil {
		return SampleSet{}, err
	}
	if _, err := s.db.Exec(`DELETE FROM sample_logs WHERE application_id = ?`, appID); err != nil {
		return SampleSet{}, err
	}
	return SampleSet{ApplicationID: appID, Lines: []string{}}, nil
}

func (s *Store) sampleCount(appID string) (int, error) {
	var n sql.NullInt64
	err := s.db.QueryRow(`SELECT line_count FROM sample_logs WHERE application_id = ?`, appID).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return int(n.Int64), nil
}

func decodeLines(raw string) ([]string, error) {
	if raw == "" {
		return []string{}, nil
	}
	var lines []string
	if err := json.Unmarshal([]byte(raw), &lines); err != nil {
		return nil, fmt.Errorf("sample lines: %w", err)
	}
	if lines == nil {
		lines = []string{}
	}
	return lines, nil
}
