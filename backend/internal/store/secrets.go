package store

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/darkflare/backend/internal/secret"
)

var secretConfigKeys = map[string]struct{}{
	"password":              {},
	"username":              {},
	"user":                  {},
	"user_name":             {},
	"api_key":               {},
	"apikey":                {},
	"token":                 {},
	"service_account_token": {},
}

func (s *Store) seal(plain string) (string, error) {
	if plain == "" || (s.box != nil && s.box.Sealed(plain)) {
		return plain, nil
	}
	if s.box == nil {
		return "", secret.ErrNotConfigured
	}
	return s.box.Encrypt(plain)
}

func (s *Store) open(stored string) (string, error) {
	if stored == "" || s.box == nil || !s.box.Sealed(stored) {
		if s.box == nil && s.boxSealed(stored) {
			return "", secret.ErrNotConfigured
		}
		return stored, nil
	}
	return s.box.Decrypt(stored)
}

func (s *Store) boxSealed(stored string) bool {
	return strings.HasPrefix(stored, "enc:v1:")
}

func (s *Store) sealConnector(c *Connector) error {
	var err error
	if c.UserName, err = s.seal(c.UserName); err != nil {
		return err
	}
	if c.Password, err = s.seal(c.Password); err != nil {
		return err
	}
	if c.APIKey, err = s.seal(c.APIKey); err != nil {
		return err
	}
	if c.LogSource, err = s.sealIfCredentialURL(c.LogSource); err != nil {
		return err
	}
	c.Config, err = s.sealConfig(c.Config)
	return err
}

func (s *Store) openConnector(c *Connector) error {
	var err error
	if c.UserName, err = s.open(c.UserName); err != nil {
		return err
	}
	if c.Password, err = s.open(c.Password); err != nil {
		return err
	}
	if c.APIKey, err = s.open(c.APIKey); err != nil {
		return err
	}
	if c.LogSource, err = s.open(c.LogSource); err != nil {
		return err
	}
	c.Config, err = s.openConfig(c.Config)
	return err
}

func (s *Store) sealIfCredentialURL(value string) (string, error) {
	if !hasCredentialUserinfo(value) {
		return value, nil
	}
	return s.seal(value)
}

func (s *Store) sealConfig(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "{}" || string(raw) == "null" {
		return raw, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw, nil
	}
	changed, err := s.sealMap(m)
	if err != nil || !changed {
		return raw, err
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) sealMap(m map[string]any) (bool, error) {
	changed := false
	for key, value := range m {
		text, ok := value.(string)
		if !ok || text == "" {
			continue
		}
		_, secretKey := secretConfigKeys[key]
		if !secretKey && !(key == "dsn" && hasCredentialUserinfo(text)) {
			continue
		}
		sealed, err := s.seal(text)
		if err != nil {
			return false, err
		}
		if sealed != text {
			m[key] = sealed
			changed = true
		}
	}
	return changed, nil
}

func (s *Store) openConfig(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "{}" || string(raw) == "null" {
		return raw, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw, nil
	}
	changed := false
	for key, value := range m {
		text, ok := value.(string)
		if !ok {
			continue
		}
		plain, err := s.open(text)
		if err != nil {
			return nil, err
		}
		if plain != text {
			m[key] = plain
			changed = true
		}
	}
	if !changed {
		return raw, nil
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func hasCredentialUserinfo(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.User == nil || parsed.Host == "" {
		return false
	}
	name := parsed.User.Username()
	_, hasPassword := parsed.User.Password()
	return name != "" || hasPassword
}

func (s *Store) encryptStoredCredentials() error {
	if s == nil || s.box == nil || s.db == nil {
		return nil
	}
	rows, err := s.db.Query(`SELECT id, user_name, password, api_key, log_source, config FROM connectors`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type row struct {
		id, user, pass, key, source, cfg string
	}
	var pending []row
	for rows.Next() {
		var item row
		if err := rows.Scan(&item.id, &item.user, &item.pass, &item.key, &item.source, &item.cfg); err != nil {
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range pending {
		c := Connector{
			UserName:  item.user,
			Password:  item.pass,
			APIKey:    item.key,
			LogSource: item.source,
			Config:    json.RawMessage(item.cfg),
		}
		beforeUser, beforePass, beforeKey, beforeSource, beforeCfg := c.UserName, c.Password, c.APIKey, c.LogSource, string(c.Config)
		if err := s.sealConnector(&c); err != nil {
			return err
		}
		if c.UserName == beforeUser && c.Password == beforePass && c.APIKey == beforeKey && c.LogSource == beforeSource && string(c.Config) == beforeCfg {
			continue
		}
		if _, err := s.db.Exec(`
UPDATE connectors SET user_name = ?, password = ?, api_key = ?, log_source = ?, config = ? WHERE id = ?`,
			c.UserName, c.Password, c.APIKey, c.LogSource, string(c.Config), item.id,
		); err != nil {
			return err
		}
	}
	return nil
}
