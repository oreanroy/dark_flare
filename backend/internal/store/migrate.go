package store

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/darkflare/backend/migrations"
)

func (s *Store) Migrate() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS schema_migrations (
	name TEXT PRIMARY KEY,
	applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	for _, name := range names {
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE name = ?`, name).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range splitSQL(string(body)) {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("migration %s: %w", name, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (name, applied_at) VALUES (?, datetime('now'))`, name); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func splitSQL(body string) []string {
	var cleaned []string
	for _, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "--") {
			continue
		}
		cleaned = append(cleaned, line)
	}
	src := strings.Join(cleaned, "\n")
	var out []string
	var cur strings.Builder
	beginDepth := 0
	for i := 0; i < len(src); i++ {
		if sqlWordAt(src, i, "BEGIN") {
			beginDepth++
			cur.WriteString(src[i : i+5])
			i += 4
			continue
		}
		if beginDepth > 0 && sqlWordAt(src, i, "END") {
			beginDepth--
			cur.WriteString(src[i : i+3])
			i += 2
			continue
		}
		if src[i] == ';' && beginDepth == 0 {
			stmt := strings.TrimSpace(cur.String())
			if stmt != "" {
				out = append(out, stmt)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(src[i])
	}
	if stmt := strings.TrimSpace(cur.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}

func sqlWordAt(src string, i int, word string) bool {
	if i+len(word) > len(src) {
		return false
	}
	if !strings.EqualFold(src[i:i+len(word)], word) {
		return false
	}
	if i > 0 && sqlIdentByte(src[i-1]) {
		return false
	}
	if i+len(word) < len(src) && sqlIdentByte(src[i+len(word)]) {
		return false
	}
	return true
}

func sqlIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}
