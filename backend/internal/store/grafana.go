package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/outbound"
	"github.com/darkflare/backend/internal/secret"
)

var (
	ErrGrafanaInput = errors.New("invalid grafana token")
	ErrGrafanaToken = errors.New("unknown grafana token")
)

type GrafanaToken struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	GrafanaURL string    `json:"grafana_url,omitempty"`
	MCPURL     string    `json:"mcp_url"`
	Token      string    `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (s *Store) CreateGrafanaToken(in GrafanaToken) (GrafanaToken, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.MCPURL = strings.TrimSpace(in.MCPURL)
	in.GrafanaURL = strings.TrimSpace(in.GrafanaURL)
	in.Token = strings.TrimSpace(in.Token)
	if in.Name == "" || in.MCPURL == "" || in.Token == "" {
		return GrafanaToken{}, fmt.Errorf("%w: name, mcp url, and token are required", ErrGrafanaInput)
	}
	if err := requireHTTPURL(in.MCPURL); err != nil {
		return GrafanaToken{}, fmt.Errorf("%w: mcp url %v", ErrGrafanaInput, err)
	}
	if in.GrafanaURL != "" {
		if err := requireHTTPURL(in.GrafanaURL); err != nil {
			return GrafanaToken{}, fmt.Errorf("%w: grafana url %v", ErrGrafanaInput, err)
		}
	}
	if s == nil || s.box == nil {
		return GrafanaToken{}, secret.ErrNotConfigured
	}
	enc, err := s.box.Encrypt(in.Token)
	if err != nil {
		return GrafanaToken{}, err
	}
	t := now()
	in.ID = newID()
	in.CreatedAt = t
	in.UpdatedAt = t
	if _, err := s.db.Exec(`
INSERT INTO grafana_tokens (id, name, grafana_url, mcp_url, token, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.Name, in.GrafanaURL, in.MCPURL, enc, t.Format(time.RFC3339), t.Format(time.RFC3339),
	); err != nil {
		return GrafanaToken{}, err
	}
	in.Token = ""
	return in, nil
}

func (s *Store) ListGrafanaTokens() ([]GrafanaToken, error) {
	rows, err := s.db.Query(`
SELECT id, name, grafana_url, mcp_url, created_at, updated_at
FROM grafana_tokens ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]GrafanaToken, 0)
	for rows.Next() {
		item, err := scanGrafanaToken(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetGrafanaToken returns the token decrypted for a connector read.
func (s *Store) GetGrafanaToken(id string) (GrafanaToken, error) {
	row := s.db.QueryRow(`
SELECT id, name, grafana_url, mcp_url, token, created_at, updated_at
FROM grafana_tokens WHERE id = ?`, id)
	item, err := scanGrafanaToken(row, true)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return GrafanaToken{}, ErrGrafanaToken
		}
		return GrafanaToken{}, err
	}
	if s == nil || s.box == nil {
		return GrafanaToken{}, secret.ErrNotConfigured
	}
	plain, err := s.box.Decrypt(item.Token)
	if err != nil {
		return GrafanaToken{}, err
	}
	item.Token = plain
	return item, nil
}

// MaterializeConnector copies a Grafana token into the in-memory config used to open a connector.
// The plaintext token is not written back to the database.
func (s *Store) MaterializeConnector(c Connector) (Connector, error) {
	if c.Type != "grafana_mcp" {
		return c, nil
	}
	cfg := map[string]any{}
	if len(c.Config) > 0 {
		if err := json.Unmarshal(c.Config, &cfg); err != nil {
			return Connector{}, err
		}
	}
	tokenID, _ := cfg["token_id"].(string)
	tokenID = strings.TrimSpace(tokenID)
	if tokenID != "" {
		tok, err := s.GetGrafanaToken(tokenID)
		if err != nil {
			return Connector{}, err
		}
		if strings.TrimSpace(tok.Token) != "" {
			cfg["token"] = tok.Token
		}
		if strings.TrimSpace(strOf(cfg["mcp_url"])) == "" {
			cfg["mcp_url"] = tok.MCPURL
		}
		if strings.TrimSpace(strOf(cfg["grafana_url"])) == "" {
			cfg["grafana_url"] = tok.GrafanaURL
		}
	}
	if strings.TrimSpace(strOf(cfg["mcp_url"])) == "" {
		return Connector{}, fmt.Errorf("grafana connector is missing an mcp url")
	}
	if strings.TrimSpace(strOf(cfg["dashboard_uid"])) == "" && c.LogSource != "" {
		cfg["dashboard_uid"] = c.LogSource
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return Connector{}, err
	}
	c.Config = raw
	return c, nil
}

func scanGrafanaToken(row scanner, withToken bool) (GrafanaToken, error) {
	var item GrafanaToken
	var created, updated string
	if withToken {
		if err := row.Scan(&item.ID, &item.Name, &item.GrafanaURL, &item.MCPURL, &item.Token, &created, &updated); err != nil {
			return GrafanaToken{}, err
		}
	} else if err := row.Scan(&item.ID, &item.Name, &item.GrafanaURL, &item.MCPURL, &created, &updated); err != nil {
		return GrafanaToken{}, err
	}
	item.CreatedAt, _ = time.Parse(time.RFC3339, created)
	item.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return item, nil
}

func requireHTTPURL(raw string) error {
	if err := outbound.CheckShape(raw); err != nil {
		return fmt.Errorf("must be an http(s) url: %w", err)
	}
	return nil
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}
