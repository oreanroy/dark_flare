package store

import (
	"strings"
	"time"
)

type Grammar struct {
	ID            string    `json:"id"`
	ApplicationID string    `json:"application_id"`
	Grammar       string    `json:"grammar"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ParserArtifact struct {
	ID            string    `json:"id"`
	GrammarID     string    `json:"grammar_id"`
	ApplicationID string    `json:"application_id"`
	Parser        string    `json:"parser"`
	SuccessRate   float64   `json:"success_rate"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ParserRun struct {
	ID              string    `json:"id"`
	ParserID        string    `json:"parser_id"`
	SampledLogLines string    `json:"sampled_log_lines"`
	Success         float64   `json:"success"`
	CreatedAt       time.Time `json:"created_at"`
}

func (s *Store) SaveParserArtifacts(appID, ebnf, parserSrc string, success float64, sample []string) (Grammar, ParserArtifact, ParserRun, error) {
	t := now()
	g := Grammar{ID: newID(), ApplicationID: appID, Grammar: ebnf, CreatedAt: t, UpdatedAt: t}
	p := ParserArtifact{ID: newID(), GrammarID: g.ID, ApplicationID: appID, Parser: parserSrc, SuccessRate: success, CreatedAt: t, UpdatedAt: t}
	run := ParserRun{ID: newID(), ParserID: p.ID, SampledLogLines: strings.Join(sample, "\n"), Success: success, CreatedAt: t}

	tx, err := s.db.Begin()
	if err != nil {
		return Grammar{}, ParserArtifact{}, ParserRun{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`INSERT INTO grammars (id, grammar, application_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		g.ID, g.Grammar, g.ApplicationID, g.CreatedAt.Format(time.RFC3339), g.UpdatedAt.Format(time.RFC3339)); err != nil {
		return Grammar{}, ParserArtifact{}, ParserRun{}, err
	}
	if _, err := tx.Exec(`INSERT INTO parsers (id, grammar_id, parser, application_id, success_rate, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.GrammarID, p.Parser, p.ApplicationID, p.SuccessRate, p.CreatedAt.Format(time.RFC3339), p.UpdatedAt.Format(time.RFC3339)); err != nil {
		return Grammar{}, ParserArtifact{}, ParserRun{}, err
	}
	if _, err := tx.Exec(`INSERT INTO parser_runs (id, parser_id, sampled_log_lines, success, created_at) VALUES (?, ?, ?, ?, ?)`,
		run.ID, run.ParserID, run.SampledLogLines, run.Success, run.CreatedAt.Format(time.RFC3339)); err != nil {
		return Grammar{}, ParserArtifact{}, ParserRun{}, err
	}
	if _, err := tx.Exec(`UPDATE applications SET active_grammar_id = ?, active_parser_id = ?, updated_at = ? WHERE id = ?`,
		g.ID, p.ID, t.Format(time.RFC3339), appID); err != nil {
		return Grammar{}, ParserArtifact{}, ParserRun{}, err
	}
	if err := tx.Commit(); err != nil {
		return Grammar{}, ParserArtifact{}, ParserRun{}, err
	}
	return g, p, run, nil
}

func (s *Store) GetGrammar(id string) (Grammar, error) {
	var g Grammar
	var created, updated string
	err := s.db.QueryRow(`SELECT id, grammar, application_id, created_at, updated_at FROM grammars WHERE id = ?`, id).
		Scan(&g.ID, &g.Grammar, &g.ApplicationID, &created, &updated)
	if err != nil {
		return Grammar{}, err
	}
	g.CreatedAt, _ = time.Parse(time.RFC3339, created)
	g.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return g, nil
}

func (s *Store) ConnectorType(id string) string {
	if id == "" {
		return ""
	}
	var t string
	_ = s.db.QueryRow(`SELECT type FROM connectors WHERE id = ?`, id).Scan(&t)
	return t
}
