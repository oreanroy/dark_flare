package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type Extractor struct {
	ID            string            `json:"id,omitempty"`
	ApplicationID string            `json:"application_id"`
	ParserID      string            `json:"parser_id,omitempty"`
	Code          string            `json:"extractor_code"`
	Mapping       map[string]string `json:"mapping"`
	SuccessRate   float64           `json:"success_rate"`
	Source        string            `json:"source,omitempty"`
	CreatedAt     time.Time         `json:"created_at,omitempty"`
	UpdatedAt     time.Time         `json:"updated_at,omitempty"`
}

func (s *Store) SaveExtractor(appID string, in Extractor) (Extractor, error) {
	app, err := s.GetApplication(appID)
	if err != nil {
		return Extractor{}, err
	}
	if in.Mapping == nil {
		in.Mapping = map[string]string{}
	}
	raw, err := json.Marshal(in.Mapping)
	if err != nil {
		return Extractor{}, err
	}
	if in.ParserID == "" {
		in.ParserID = app.ActiveParserID
	}
	t := now()
	ts := t.Format(time.RFC3339)

	tx, err := s.db.Begin()
	if err != nil {
		return Extractor{}, err
	}
	defer func() { _ = tx.Rollback() }()

	id := app.ExtractorID
	updated := false
	if id != "" {
		res, err := tx.Exec(`
UPDATE extractors SET parser_id = ?, extractor_code = ?, mapping = ?, success_rate = ?, source = ?, updated_at = ?
WHERE id = ? AND application_id = ?`,
			in.ParserID, in.Code, string(raw), in.SuccessRate, in.Source, ts, id, appID,
		)
		if err != nil {
			return Extractor{}, err
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			updated = true
		}
	}
	if !updated {
		id = newID()
		if _, err := tx.Exec(`
INSERT INTO extractors (id, application_id, parser_id, extractor_code, mapping, success_rate, source, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, appID, in.ParserID, in.Code, string(raw), in.SuccessRate, in.Source, ts, ts,
		); err != nil {
			return Extractor{}, err
		}
	}
	if _, err := tx.Exec(`UPDATE applications SET extractor_id = ?, updated_at = ? WHERE id = ?`, id, ts, appID); err != nil {
		return Extractor{}, err
	}
	if _, err := tx.Exec(`
INSERT INTO sync_jobs (id, application_id, frequency)
SELECT ?, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM sync_jobs WHERE application_id = ?)`,
		newID(), appID, DefaultSyncFrequency, appID,
	); err != nil {
		return Extractor{}, err
	}
	if err := tx.Commit(); err != nil {
		return Extractor{}, err
	}
	return s.GetExtractor(appID)
}

func (s *Store) GetExtractor(appID string) (Extractor, error) {
	app, err := s.GetApplication(appID)
	if err != nil {
		return Extractor{}, err
	}
	var row *sql.Row
	if app.ExtractorID != "" {
		row = s.db.QueryRow(`
SELECT id, application_id, parser_id, extractor_code, mapping, success_rate, source, created_at, updated_at
FROM extractors WHERE id = ?`, app.ExtractorID)
	} else {
		row = s.db.QueryRow(`
SELECT id, application_id, parser_id, extractor_code, mapping, success_rate, source, created_at, updated_at
FROM extractors WHERE application_id = ? ORDER BY updated_at DESC LIMIT 1`, appID)
	}
	out, err := scanExtractor(row)
	if err == sql.ErrNoRows {
		return Extractor{ApplicationID: appID, Mapping: map[string]string{}}, nil
	}
	return out, err
}

func (s *Store) GetParserArtifact(id string) (ParserArtifact, error) {
	var p ParserArtifact
	var created, updated string
	err := s.db.QueryRow(`
SELECT id, grammar_id, parser, application_id, success_rate, created_at, updated_at
FROM parsers WHERE id = ?`, id).
		Scan(&p.ID, &p.GrammarID, &p.Parser, &p.ApplicationID, &p.SuccessRate, &created, &updated)
	if err != nil {
		return ParserArtifact{}, err
	}
	p.CreatedAt, _ = time.Parse(time.RFC3339, created)
	p.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return p, nil
}

func scanExtractor(row scanner) (Extractor, error) {
	var out Extractor
	var parserID sql.NullString
	var raw, created, updated, source string
	err := row.Scan(&out.ID, &out.ApplicationID, &parserID, &out.Code, &raw, &out.SuccessRate, &source, &created, &updated)
	if err != nil {
		return Extractor{}, err
	}
	out.ParserID = parserID.String
	out.Source = source
	out.Mapping = map[string]string{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out.Mapping); err != nil {
			return Extractor{}, fmt.Errorf("extractor mapping: %w", err)
		}
	}
	out.CreatedAt, _ = time.Parse(time.RFC3339, created)
	out.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return out, nil
}
