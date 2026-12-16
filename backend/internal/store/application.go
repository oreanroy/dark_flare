package store

import (
	"database/sql"
	"encoding/json"
	"errors"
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
	ExtractorID      string     `json:"extractor_id,omitempty"`
	Connector        *Connector `json:"connector,omitempty"`
	ConnectorType    string     `json:"connector_type,omitempty"`
	LogSource        string     `json:"log_source,omitempty"`
	SampleCount      int        `json:"sample_count"`
	ParserSuccess    *float64   `json:"parser_success,omitempty"`
	MetadataFields   []string   `json:"metadata_fields,omitempty"`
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
	HasPassword   bool            `json:"has_password,omitempty"`
	HasAPIKey     bool            `json:"has_api_key,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

func (c Connector) Public() Connector {
	out := c
	out.HasPassword = out.Password != ""
	out.HasAPIKey = out.APIKey != ""
	out.Password = ""
	out.APIKey = ""
	out.Config = redactConfig(out.Config)
	return out
}

func redactConfig(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	_, hasToken := m["token"]
	_, hasService := m["service_account_token"]
	if !hasToken && !hasService {
		return raw
	}
	delete(m, "token")
	delete(m, "service_account_token")
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

func (s *Store) ListApplications() ([]Application, error) {
	rows, err := s.db.Query(`
SELECT id, name, type, subtype, active, active_parser_id, active_grammar_id, connector_id, metadata_schema_id, extractor_id, created_at, updated_at
FROM applications ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	items := make([]Application, 0)
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// Close rows before running follow-up queries because SetMaxOpenConns(1) limits the pool to a single connection.
	for i := range items {
		if err := s.attachApplicationDetails(&items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *Store) GetApplication(id string) (Application, error) {
	row := s.db.QueryRow(`
SELECT id, name, type, subtype, active, active_parser_id, active_grammar_id, connector_id, metadata_schema_id, extractor_id, created_at, updated_at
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
	if err := s.attachApplicationDetails(&a); err != nil {
		return Application{}, err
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
		stored := conn
		if err := s.sealConnector(&stored); err != nil {
			return Application{}, err
		}
		if _, err := tx.Exec(`
INSERT INTO connectors (id, application_id, log_source, user_name, password, type, api_key, config, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			stored.ID, a.ID, stored.LogSource, stored.UserName, stored.Password, stored.Type, stored.APIKey, string(stored.Config),
			stored.CreatedAt.Format(time.RFC3339), stored.UpdatedAt.Format(time.RFC3339),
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

	if _, err := tx.Exec(`
INSERT INTO analyse_jobs (id, application_id, frequency)
SELECT ?, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM analyse_jobs WHERE application_id = ?)`,
		newID(), a.ID, DefaultAnalyseFrequency, a.ID,
	); err != nil {
		return Application{}, err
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
	if err := s.openConnector(&c); err != nil {
		return Connector{}, err
	}
	return c, nil
}

// UpsertConnector replaces the connector for an application.
// A blank password or API key keeps the secret already stored.
func (s *Store) UpsertConnector(appID string, incoming Connector) (Application, error) {
	app, err := s.GetApplication(appID)
	if err != nil {
		return Application{}, err
	}
	if incoming.Type == "" {
		return Application{}, fmt.Errorf("connector type is required")
	}
	if len(incoming.Config) == 0 {
		incoming.Config = json.RawMessage(`{}`)
	}
	t := now()
	if app.ConnectorID == "" {
		incoming.ID = newID()
		incoming.ApplicationID = appID
		incoming.CreatedAt = t
		incoming.UpdatedAt = t
		tx, err := s.db.Begin()
		if err != nil {
			return Application{}, err
		}
		defer func() { _ = tx.Rollback() }()
		stored := incoming
		if err := s.sealConnector(&stored); err != nil {
			return Application{}, err
		}
		if _, err := tx.Exec(`
INSERT INTO connectors (id, application_id, log_source, user_name, password, type, api_key, config, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			stored.ID, appID, stored.LogSource, stored.UserName, stored.Password, stored.Type, stored.APIKey, string(stored.Config),
			stored.CreatedAt.Format(time.RFC3339), stored.UpdatedAt.Format(time.RFC3339),
		); err != nil {
			return Application{}, err
		}
		if _, err := tx.Exec(`UPDATE applications SET connector_id = ?, updated_at = ? WHERE id = ?`, incoming.ID, t.Format(time.RFC3339), appID); err != nil {
			return Application{}, err
		}
		if err := tx.Commit(); err != nil {
			return Application{}, err
		}
		return s.GetApplication(appID)
	}

	existing, err := s.GetConnector(app.ConnectorID)
	if err != nil {
		return Application{}, err
	}
	if incoming.Password == "" {
		incoming.Password = existing.Password
	}
	if incoming.APIKey == "" {
		incoming.APIKey = existing.APIKey
	}
	stored := incoming
	if err := s.sealConnector(&stored); err != nil {
		return Application{}, err
	}
	if _, err := s.db.Exec(`
UPDATE connectors
SET log_source = ?, user_name = ?, password = ?, type = ?, api_key = ?, config = ?, updated_at = ?
WHERE id = ?`,
		stored.LogSource, stored.UserName, stored.Password, stored.Type, stored.APIKey, string(stored.Config),
		t.Format(time.RFC3339), existing.ID,
	); err != nil {
		return Application{}, err
	}
	if _, err := s.db.Exec(`UPDATE applications SET updated_at = ? WHERE id = ?`, t.Format(time.RFC3339), appID); err != nil {
		return Application{}, err
	}
	return s.GetApplication(appID)
}

func (s *Store) attachApplicationDetails(a *Application) error {
	if a.Connector != nil {
		a.ConnectorType = a.Connector.Type
		a.LogSource = a.Connector.LogSource
	} else if a.ConnectorID != "" {
		c, err := s.GetConnector(a.ConnectorID)
		if err == nil {
			pub := c.Public()
			a.Connector = &pub
			a.ConnectorType = pub.Type
			a.LogSource = pub.LogSource
		} else {
			a.ConnectorType = s.ConnectorType(a.ConnectorID)
		}
	}
	n, err := s.sampleCount(a.ID)
	if err != nil {
		return err
	}
	a.SampleCount = n
	if a.ActiveParserID != "" {
		var rate float64
		err := s.db.QueryRow(`SELECT success_rate FROM parsers WHERE id = ?`, a.ActiveParserID).Scan(&rate)
		if err == nil {
			a.ParserSuccess = &rate
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if a.MetadataSchemaID != "" {
		fields, err := s.metadataSchemaFields(a.MetadataSchemaID)
		if err != nil {
			return err
		}
		if len(fields) > 0 {
			a.MetadataFields = fields
		}
	}
	return nil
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
	var parserID, grammarID, connectorID, schemaID, extractorID sql.NullString
	if err := row.Scan(
		&a.ID, &a.Name, &a.Type, &a.Subtype, &active, &parserID, &grammarID, &connectorID, &schemaID, &extractorID, &created, &updated,
	); err != nil {
		return Application{}, err
	}
	a.Active = active != 0
	a.ActiveParserID = parserID.String
	a.ActiveGrammarID = grammarID.String
	a.ConnectorID = connectorID.String
	a.MetadataSchemaID = schemaID.String
	a.ExtractorID = extractorID.String
	a.CreatedAt, _ = time.Parse(time.RFC3339, created)
	a.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return a, nil
}
