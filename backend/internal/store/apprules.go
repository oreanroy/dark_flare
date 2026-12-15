package store

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/darkflare/backend/internal/anomaly_rules"
)

type ApplicationRule struct {
	ID            string             `json:"id"`
	ApplicationID string             `json:"application_id"`
	Name          string             `json:"name"`
	Description   string             `json:"description"`
	Severity      string             `json:"severity"`
	Kind          string             `json:"kind"`
	Framework     string             `json:"framework"`
	FrameworkID   string             `json:"framework_id"`
	Spec          anomaly_rules.Spec `json:"spec"`
	Enabled       bool               `json:"enabled"`
	CreatedAt     time.Time          `json:"created_at"`
	UpdatedAt     time.Time          `json:"updated_at"`
}

func (r ApplicationRule) AsRule() anomaly_rules.Rule {
	return anomaly_rules.Rule{
		ID:            r.ID,
		Name:          r.Name,
		Description:   r.Description,
		Severity:      r.Severity,
		Kind:          r.Kind,
		Framework:     r.Framework,
		FrameworkID:   r.FrameworkID,
		Source:        anomaly_rules.SourceLLM,
		Enabled:       r.Enabled,
		Spec:          r.Spec,
		ApplicationID: r.ApplicationID,
	}
}

func (s *Store) ListApplicationRules(appID string) ([]ApplicationRule, error) {
	rows, err := s.db.Query(`
SELECT id, application_id, name, description, severity, kind, framework, framework_id, spec, enabled, created_at, updated_at
FROM application_rules WHERE application_id = ? ORDER BY created_at DESC`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ApplicationRule
	for rows.Next() {
		r, err := scanAppRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetApplicationRule(id string) (ApplicationRule, error) {
	row := s.db.QueryRow(`
SELECT id, application_id, name, description, severity, kind, framework, framework_id, spec, enabled, created_at, updated_at
FROM application_rules WHERE id = ?`, id)
	return scanAppRule(row)
}

func (s *Store) ReplaceApplicationRules(appID string, rules []ApplicationRule) error {
	if _, err := s.GetApplication(appID); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM application_rules WHERE application_id = ?`, appID); err != nil {
		return err
	}
	t := now()
	ts := t.Format(time.RFC3339)
	for _, r := range rules {
		raw, err := json.Marshal(r.Spec)
		if err != nil {
			return err
		}
		id := newID()
		en := 1
		if !r.Enabled {
			en = 0
		}
		kind := r.Kind
		if kind == "" {
			kind = r.Spec.Kind
		}
		if kind == "" {
			kind = anomaly_rules.KindMatch
		}
		if _, err := tx.Exec(`
INSERT INTO application_rules (id, application_id, name, description, severity, kind, framework, framework_id, spec, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, appID, r.Name, r.Description, r.Severity, kind, r.Framework, r.FrameworkID, string(raw), en, ts, ts,
		); err != nil {
			return fmt.Errorf("insert rule %q: %w", r.Name, err)
		}
	}
	return tx.Commit()
}

func (s *Store) SetApplicationRuleEnabled(id string, enabled bool) (ApplicationRule, error) {
	existing, err := s.GetApplicationRule(id)
	if err != nil {
		return ApplicationRule{}, err
	}
	en := 0
	if enabled {
		en = 1
	}
	ts := now().Format(time.RFC3339)
	_, err = s.db.Exec(`UPDATE application_rules SET enabled = ?, updated_at = ? WHERE id = ?`, en, ts, id)
	if err != nil {
		return ApplicationRule{}, err
	}
	existing.Enabled = enabled
	existing.UpdatedAt = now()
	return existing, nil
}

func scanAppRule(sc scanner) (ApplicationRule, error) {
	var r ApplicationRule
	var spec, created, updated string
	var enabled int
	if err := sc.Scan(&r.ID, &r.ApplicationID, &r.Name, &r.Description, &r.Severity, &r.Kind, &r.Framework, &r.FrameworkID, &spec, &enabled, &created, &updated); err != nil {
		return ApplicationRule{}, err
	}
	r.Enabled = enabled == 1
	if spec != "" {
		_ = json.Unmarshal([]byte(spec), &r.Spec)
	}
	r.CreatedAt, _ = time.Parse(time.RFC3339, created)
	r.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return r, nil
}
