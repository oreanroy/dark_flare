package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/connectors/sqlsrc"
	_ "modernc.org/sqlite"
)

func TestSQLiteWindow(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "logs.db")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE logs (ts DATETIME, line TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO logs VALUES (?, ?), (?, ?), (?, ?)`,
		time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC), "a",
		time.Date(2015, 5, 17, 9, 0, 0, 0, time.UTC), "b",
		time.Date(2015, 5, 17, 11, 0, 0, 0, time.UTC), "c",
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	c, err := Open(mustJSON(t, Config{Config: sqlsrc.Config{DSN: dsn}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	recs, err := c.Read(context.Background(), connectors.Window{
		From: time.Date(2015, 5, 17, 8, 30, 0, 0, time.UTC),
		To:   time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Line != "b" {
		t.Fatalf("%+v", recs)
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
