package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type Application struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Type             string     `json:"type"`
	Subtype          string     `json:"subtype"`
	Active           bool       `json:"active"`
	ActiveParserID   string     `json:"active_parser_id,omitempty"`
	ActiveGrammarID  string     `json:"active_grammar_id,omitempty"`
	ConnectorID      string     `json:"connector_id,omitempty"`
	MetadataSchemaID string     `json:"metadata_schema_id,omitempty"`
	Connector        *Connector `json:"connector,omitempty"`
	ConnectorType    string     `json:"connector_type,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type Connector struct {
	ID            string          `json:"id"`
	ApplicationID string          `json:"application_id"`
	Type          string          `json:"type"`
	LogSource     string          `json:"log_source,omitempty"`
	UserName      string          `json:"username,omitempty"`
	Password      string          `json:"password,omitempty"`
	APIKey        string          `json:"api_key,omitempty"`
	Config        json.RawMessage `json:"config,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

func (c Connector) Public() Connector {
	out := c
	if out.Password != "" {
		out.Password = ""
	}
	if out.APIKey != "" {
		out.APIKey = ""
	}
	return out
}

func (s *Store) ListApplications() ([]Application, error) {
	rows, err := s.db.Query(`
SELECT id, name, type, subtype, active, active_parser_id, active_grammar_id, connector_id, metadata_schema_id, created_at, updated_at
FROM applications ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Application, 0)
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			return nil, err
		}
		a.ConnectorType = s.ConnectorType(a.ConnectorID)
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) GetApplication(id string) (Application, error) {
	row := s.db.QueryRow(`
SELECT id, name, type, subtype, active, active_parser_id, active_grammar_id, connector_id, metadata_schema_id, created_at, updated_at
FROM applications WHERE id = ?`, id)
	a, err := scanApplication(row)
	if err != nil {
		return Application{}, err
	}
	if a.ConnectorID != "" {
		c, err := s.GetConnector(a.ConnectorID)
		if err == nil {
			pub := c.Public()
			a.Connector = &pub
		}
	}
	return a, nil
}

func (s *Store) CreateApplication(a Application, conn Connector) (Application, error) {
	if a.Name == "" {
		return Application{}, fmt.Errorf("name is required")
	}
	t := now()
	a.ID = newID()
	a.CreatedAt = t
	a.UpdatedAt = t
	a.Active = true
	if len(conn.Config) == 0 {
		conn.Config = json.RawMessage(`{}`)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return Application{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
INSERT INTO applications (id, name, type, subtype, active, active_parser_id, active_grammar_id, connector_id, metadata_schema_id, created_at, updated_at)
VALUES (?, ?, ?, ?, 1, NULL, NULL, NULL, NULL, ?, ?)`,
		a.ID, a.Name, a.Type, a.Subtype, a.CreatedAt.Format(time.RFC3339), a.UpdatedAt.Format(time.RFC3339),
	); err != nil {
		return Application{}, err
	}

	if conn.Type != "" || conn.LogSource != "" || conn.UserName != "" || conn.Password != "" || conn.APIKey != "" || string(conn.Config) != "{}" {
		conn.ID = newID()
		conn.ApplicationID = a.ID
		conn.CreatedAt = t
		conn.UpdatedAt = t
		if _, err := tx.Exec(`
INSERT INTO connectors (id, application_id, log_source, user_name, password, type, api_key, config, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			conn.ID, a.ID, conn.LogSource, conn.UserName, conn.Password, conn.Type, conn.APIKey, string(conn.Config),
			conn.CreatedAt.Format(time.RFC3339), conn.UpdatedAt.Format(time.RFC3339),
		); err != nil {
			return Application{}, err
		}
		if _, err := tx.Exec(`UPDATE applications SET connector_id = ? WHERE id = ?`, conn.ID, a.ID); err != nil {
			return Application{}, err
		}
		a.ConnectorID = conn.ID
		pub := conn.Public()
		a.Connector = &pub
	}

	if err := tx.Commit(); err != nil {
		return Application{}, err
	}
	return a, nil
}

func (s *Store) GetConnector(id string) (Connector, error) {
	var c Connector
	var created, updated, cfg string
	err := s.db.QueryRow(`
SELECT id, application_id, log_source, user_name, password, type, api_key, config, created_at, updated_at
FROM connectors WHERE id = ?`, id).Scan(
		&c.ID, &c.ApplicationID, &c.LogSource, &c.UserName, &c.Password, &c.Type, &c.APIKey, &cfg, &created, &updated,
	)
	if err != nil {
		return Connector{}, err
	}
	c.Config = json.RawMessage(cfg)
	c.CreatedAt, _ = time.Parse(time.RFC3339, created)
	c.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return c, nil
}

func (s *Store) UpdateApplication(id string, a Application) (Application, error) {
	existing, err := s.GetApplication(id)
	if err != nil {
		return Application{}, err
	}
	if a.Name != "" {
		existing.Name = a.Name
	}
	if a.Type != "" {
		existing.Type = a.Type
	}
	if a.Subtype != "" {
		existing.Subtype = a.Subtype
	}
	existing.UpdatedAt = now()
	_, err = s.db.Exec(
		`UPDATE applications SET name = ?, type = ?, subtype = ?, updated_at = ? WHERE id = ?`,
		existing.Name, existing.Type, existing.Subtype, existing.UpdatedAt.Format(time.RFC3339), id,
	)
	if err != nil {
		return Application{}, err
	}
	return existing, nil
}

func scanApplication(row scanner) (Application, error) {
	var a Application
	var created, updated string
	var active int
	var parserID, grammarID, connectorID, schemaID sql.NullString
	if err := row.Scan(
		&a.ID, &a.Name, &a.Type, &a.Subtype, &active, &parserID, &grammarID, &connectorID, &schemaID, &created, &updated,
	); err != nil {
		return Application{}, err
	}
	a.Active = active != 0
	a.ActiveParserID = parserID.String
	a.ActiveGrammarID = grammarID.String
	a.ConnectorID = connectorID.String
	a.MetadataSchemaID = schemaID.String
	a.CreatedAt, _ = time.Parse(time.RFC3339, created)
	a.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return a, nil
}
