package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// MetadataSchema stores the curated security metadata fields for an application.
type MetadataSchema struct {
	ID              string    `json:"id,omitempty"`
	ApplicationID   string    `json:"application_id"`
	Fields          []string  `json:"fields"`
	ApplicationType string    `json:"application_type"`
	CreatedAt       time.Time `json:"created_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

// SaveMetadataSchema creates or updates the active metadata schema for an application.
func (s *Store) SaveMetadataSchema(appID, appType string, fields []string) (MetadataSchema, error) {
	app, err := s.GetApplication(appID)
	if err != nil {
		return MetadataSchema{}, err
	}
	cleaned := cleanMetadataFields(fields)
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return MetadataSchema{}, err
	}
	if strings.TrimSpace(appType) == "" {
		appType = strings.Trim(app.Type+"/"+app.Subtype, "/")
	}
	t := now()
	ts := t.Format(time.RFC3339)

	tx, err := s.db.Begin()
	if err != nil {
		return MetadataSchema{}, err
	}
	defer func() { _ = tx.Rollback() }()

	schemaID := app.MetadataSchemaID
	updatedExisting := false
	if schemaID != "" {
		res, err := tx.Exec(
			`UPDATE metadata_schemas SET fields = ?, application_type = ?, updated_at = ? WHERE id = ? AND application_id = ?`,
			string(raw), appType, ts, schemaID, appID,
		)
		if err != nil {
			return MetadataSchema{}, err
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			updatedExisting = true
		}
	}
	if !updatedExisting {
		schemaID = newID()
		if _, err := tx.Exec(
			`INSERT INTO metadata_schemas (id, application_id, fields, application_type, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			schemaID, appID, string(raw), appType, ts, ts,
		); err != nil {
			return MetadataSchema{}, err
		}
	}
	if _, err := tx.Exec(
		`UPDATE applications SET metadata_schema_id = ?, updated_at = ? WHERE id = ?`,
		schemaID, ts, appID,
	); err != nil {
		return MetadataSchema{}, err
	}
	if err := tx.Commit(); err != nil {
		return MetadataSchema{}, err
	}
	return s.GetMetadataSchema(appID)
}

// GetMetadataSchema returns the active metadata schema for an application.
// If none has been saved yet, it returns an empty field slice.
func (s *Store) GetMetadataSchema(appID string) (MetadataSchema, error) {
	app, err := s.GetApplication(appID)
	if err != nil {
		return MetadataSchema{}, err
	}
	var row *sql.Row
	if app.MetadataSchemaID != "" {
		row = s.db.QueryRow(
			`SELECT id, application_id, fields, application_type, created_at, updated_at FROM metadata_schemas WHERE id = ?`,
			app.MetadataSchemaID,
		)
	} else {
		row = s.db.QueryRow(
			`SELECT id, application_id, fields, application_type, created_at, updated_at FROM metadata_schemas WHERE application_id = ? ORDER BY updated_at DESC LIMIT 1`,
			appID,
		)
	}

	var out MetadataSchema
	var rawFields, created, updated string
	err = row.Scan(&out.ID, &out.ApplicationID, &rawFields, &out.ApplicationType, &created, &updated)
	if err == sql.ErrNoRows {
		return MetadataSchema{
			ApplicationID:   appID,
			Fields:          []string{},
			ApplicationType: strings.Trim(app.Type+"/"+app.Subtype, "/"),
		}, nil
	}
	if err != nil {
		return MetadataSchema{}, err
	}
	out.Fields, err = decodeLines(rawFields)
	if err != nil {
		return MetadataSchema{}, fmt.Errorf("metadata schema fields: %w", err)
	}
	out.CreatedAt, _ = time.Parse(time.RFC3339, created)
	out.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return out, nil
}

func (s *Store) metadataSchemaFields(schemaID string) ([]string, error) {
	if schemaID == "" {
		return nil, nil
	}
	var raw string
	err := s.db.QueryRow(`SELECT fields FROM metadata_schemas WHERE id = ?`, schemaID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeLines(raw)
}

func cleanMetadataFields(fields []string) []string {
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}
