package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/darkflare/backend/internal/secret"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type Store struct {
	db  *sql.DB
	box *secret.Box
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

// SetBox installs the cipher for connector credentials and Grafana tokens.
// Credentials already stored in plaintext are encrypted before the call returns.
func (s *Store) SetBox(box *secret.Box) error {
	if s == nil {
		return nil
	}
	s.box = box
	return s.encryptStoredCredentials()
}

type Parser struct {
	ID            string          `json:"id"`
	ApplicationID string          `json:"application_id"`
	Name          string          `json:"name"`
	Version       int             `json:"version"`
	Status        string          `json:"status"`
	Spec          json.RawMessage `json:"spec"`
	Confidence    float64         `json:"confidence"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

type Rule struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Expression  string    `json:"expression"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Workflow struct {
	ID            string     `json:"id"`
	ApplicationID string     `json:"application_id"`
	Kind          string     `json:"kind"`
	Status        string     `json:"status"`
	Schedule      string     `json:"schedule"`
	LastRunAt     *time.Time `json:"last_run_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

func newID() string { return uuid.NewString() }

func (s *Store) DeleteApplication(id string) error {
	res, err := s.db.Exec(`DELETE FROM applications WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListParsers() ([]Parser, error) {
	rows, err := s.db.Query(`SELECT id, application_id, name, version, status, spec, confidence, created_at, updated_at FROM parsers ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Parser, 0)
	for rows.Next() {
		p, err := scanParser(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (s *Store) GetParser(id string) (Parser, error) {
	row := s.db.QueryRow(`SELECT id, application_id, name, version, status, spec, confidence, created_at, updated_at FROM parsers WHERE id = ?`, id)
	return scanParser(row)
}

func (s *Store) CreateParser(p Parser) (Parser, error) {
	if _, err := s.GetApplication(p.ApplicationID); err != nil {
		return Parser{}, err
	}
	t := now()
	p.ID = newID()
	p.CreatedAt = t
	p.UpdatedAt = t
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Status == "" {
		p.Status = "draft"
	}
	if len(p.Spec) == 0 {
		p.Spec = json.RawMessage(`{}`)
	}
	_, err := s.db.Exec(
		`INSERT INTO parsers (id, application_id, name, version, status, spec, confidence, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.ApplicationID, p.Name, p.Version, p.Status, string(p.Spec), p.Confidence, p.CreatedAt.Format(time.RFC3339), p.UpdatedAt.Format(time.RFC3339),
	)
	return p, err
}

func (s *Store) UpdateParser(id string, p Parser) (Parser, error) {
	existing, err := s.GetParser(id)
	if err != nil {
		return Parser{}, err
	}
	if p.Name != "" {
		existing.Name = p.Name
	}
	if p.ApplicationID != "" {
		existing.ApplicationID = p.ApplicationID
	}
	if p.Version != 0 {
		existing.Version = p.Version
	}
	if p.Status != "" {
		existing.Status = p.Status
	}
	if len(p.Spec) > 0 {
		existing.Spec = p.Spec
	}
	if p.Confidence != 0 {
		existing.Confidence = p.Confidence
	}
	existing.UpdatedAt = now()
	_, err = s.db.Exec(
		`UPDATE parsers SET application_id = ?, name = ?, version = ?, status = ?, spec = ?, confidence = ?, updated_at = ? WHERE id = ?`,
		existing.ApplicationID, existing.Name, existing.Version, existing.Status, string(existing.Spec), existing.Confidence, existing.UpdatedAt.Format(time.RFC3339), id,
	)
	return existing, err
}

func (s *Store) DeleteParser(id string) error {
	return deleteByID(s.db, `DELETE FROM parsers WHERE id = ?`, id)
}

func (s *Store) ListRules() ([]Rule, error) {
	rows, err := s.db.Query(`SELECT id, name, description, expression, enabled, created_at, updated_at FROM rules ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Rule, 0)
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

func (s *Store) GetRule(id string) (Rule, error) {
	row := s.db.QueryRow(`SELECT id, name, description, expression, enabled, created_at, updated_at FROM rules WHERE id = ?`, id)
	return scanRule(row)
}

func (s *Store) CreateRule(r Rule) (Rule, error) {
	t := now()
	r.ID = newID()
	r.CreatedAt = t
	r.UpdatedAt = t
	enabled := 0
	if r.Enabled {
		enabled = 1
	}
	_, err := s.db.Exec(
		`INSERT INTO rules (id, name, description, expression, enabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Name, r.Description, r.Expression, enabled, r.CreatedAt.Format(time.RFC3339), r.UpdatedAt.Format(time.RFC3339),
	)
	return r, err
}

func (s *Store) UpdateRule(id string, r Rule) (Rule, error) {
	existing, err := s.GetRule(id)
	if err != nil {
		return Rule{}, err
	}
	if r.Name != "" {
		existing.Name = r.Name
	}
	if r.Description != "" {
		existing.Description = r.Description
	}
	if r.Expression != "" {
		existing.Expression = r.Expression
	}
	existing.Enabled = r.Enabled
	existing.UpdatedAt = now()
	enabled := 0
	if existing.Enabled {
		enabled = 1
	}
	_, err = s.db.Exec(
		`UPDATE rules SET name = ?, description = ?, expression = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		existing.Name, existing.Description, existing.Expression, enabled, existing.UpdatedAt.Format(time.RFC3339), id,
	)
	return existing, err
}

func (s *Store) DeleteRule(id string) error {
	return deleteByID(s.db, `DELETE FROM rules WHERE id = ?`, id)
}

func (s *Store) ListWorkflows() ([]Workflow, error) {
	rows, err := s.db.Query(`SELECT id, application_id, kind, status, schedule, last_run_at, created_at, updated_at FROM workflows ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Workflow, 0)
	for rows.Next() {
		w, err := scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

func (s *Store) GetWorkflow(id string) (Workflow, error) {
	row := s.db.QueryRow(`SELECT id, application_id, kind, status, schedule, last_run_at, created_at, updated_at FROM workflows WHERE id = ?`, id)
	return scanWorkflow(row)
}

func (s *Store) CreateWorkflow(w Workflow) (Workflow, error) {
	if _, err := s.GetApplication(w.ApplicationID); err != nil {
		return Workflow{}, err
	}
	t := now()
	w.ID = newID()
	w.CreatedAt = t
	w.UpdatedAt = t
	if w.Kind == "" {
		w.Kind = "ingest_metadata"
	}
	if w.Status == "" {
		w.Status = "active"
	}
	_, err := s.db.Exec(
		`INSERT INTO workflows (id, application_id, kind, status, schedule, last_run_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, NULL, ?, ?)`,
		w.ID, w.ApplicationID, w.Kind, w.Status, w.Schedule, w.CreatedAt.Format(time.RFC3339), w.UpdatedAt.Format(time.RFC3339),
	)
	return w, err
}

func (s *Store) UpdateWorkflow(id string, w Workflow) (Workflow, error) {
	existing, err := s.GetWorkflow(id)
	if err != nil {
		return Workflow{}, err
	}
	if w.ApplicationID != "" {
		existing.ApplicationID = w.ApplicationID
	}
	if w.Kind != "" {
		existing.Kind = w.Kind
	}
	if w.Status != "" {
		existing.Status = w.Status
	}
	if w.Schedule != "" {
		existing.Schedule = w.Schedule
	}
	existing.UpdatedAt = now()
	_, err = s.db.Exec(
		`UPDATE workflows SET application_id = ?, kind = ?, status = ?, schedule = ?, updated_at = ? WHERE id = ?`,
		existing.ApplicationID, existing.Kind, existing.Status, existing.Schedule, existing.UpdatedAt.Format(time.RFC3339), id,
	)
	return existing, err
}

func (s *Store) DeleteWorkflow(id string) error {
	return deleteByID(s.db, `DELETE FROM workflows WHERE id = ?`, id)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanParser(row scanner) (Parser, error) {
	var p Parser
	var created, updated, spec string
	if err := row.Scan(&p.ID, &p.ApplicationID, &p.Name, &p.Version, &p.Status, &spec, &p.Confidence, &created, &updated); err != nil {
		return Parser{}, err
	}
	p.Spec = json.RawMessage(spec)
	p.CreatedAt, _ = time.Parse(time.RFC3339, created)
	p.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return p, nil
}

func scanRule(row scanner) (Rule, error) {
	var r Rule
	var created, updated string
	var enabled int
	if err := row.Scan(&r.ID, &r.Name, &r.Description, &r.Expression, &enabled, &created, &updated); err != nil {
		return Rule{}, err
	}
	r.Enabled = enabled != 0
	r.CreatedAt, _ = time.Parse(time.RFC3339, created)
	r.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return r, nil
}

func scanWorkflow(row scanner) (Workflow, error) {
	var w Workflow
	var created, updated string
	var lastRun sql.NullString
	if err := row.Scan(&w.ID, &w.ApplicationID, &w.Kind, &w.Status, &w.Schedule, &lastRun, &created, &updated); err != nil {
		return Workflow{}, err
	}
	if lastRun.Valid && lastRun.String != "" {
		t, err := time.Parse(time.RFC3339, lastRun.String)
		if err == nil {
			w.LastRunAt = &t
		}
	}
	w.CreatedAt, _ = time.Parse(time.RFC3339, created)
	w.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return w, nil
}

func deleteByID(db *sql.DB, query, id string) error {
	res, err := db.Exec(query, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
