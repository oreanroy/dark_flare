package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitSQLKeepsTriggerBody(t *testing.T) {
	stmts := splitSQL(`
UPDATE sync_jobs SET frequency = 300 WHERE frequency < 300;
CREATE TRIGGER trg
BEFORE INSERT ON sync_jobs
FOR EACH ROW
WHEN NEW.frequency < 300 OR NEW.frequency > 86400
BEGIN
	SELECT RAISE(ABORT, 'frequency must be between 5 minutes and 1 day');
END;
`)
	if len(stmts) != 2 {
		t.Fatalf("stmts=%d %#v", len(stmts), stmts)
	}
	if !strings.Contains(stmts[1], "RAISE") || !strings.Contains(stmts[1], "END") {
		t.Fatalf("trigger split: %q", stmts[1])
	}
}

func TestInitialMigrationCreatesREADMETables(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"applications",
		"grammars",
		"parsers",
		"metadata_schemas",
		"connectors",
		"parser_runs",
		"extractors",
		"sync_jobs",
		"application_rules",
		"analyse_jobs",
		"security_incidents",
		"grafana_tokens",
		"investigations",
		"investigation_incidents",
	}
	for _, table := range want {
		var name string
		err := st.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name)
		if err != nil {
			t.Fatalf("table %s: %v", table, err)
		}
	}

	var n int
	if err := st.db.QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 10 {
		t.Fatalf("schema_migrations=%d", n)
	}
	var count int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('applications') WHERE name = 'subtype'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("applications.subtype missing")
	}
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('applications') WHERE name = 'extractor_id'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("applications.extractor_id missing")
	}
}
