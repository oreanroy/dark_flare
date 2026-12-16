package file

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/darkflare/backend/connectors"
)

func TestFileReadWindow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	body := `93.180.71.3 - - [17/May/2015:08:05:32 +0000] "GET /a HTTP/1.1" 304 0
93.180.71.3 - - [17/May/2015:09:05:32 +0000] "GET /b HTTP/1.1" 200 10
93.180.71.3 - - [17/May/2015:10:05:32 +0000] "GET /c HTTP/1.1" 200 11
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DARKFLARE_LOG_ROOT", dir)
	c, err := Open(mustJSON(t, Config{Path: path}))
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2015, 5, 17, 8, 30, 0, 0, time.UTC)
	to := time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC)
	recs, err := c.Read(context.Background(), connectors.Window{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Line[len(recs[0].Line)-1:] == "" {
		t.Fatalf("%+v", recs)
	}
	if recs[0].Timestamp.Hour() != 9 {
		t.Fatalf("ts=%v", recs[0].Timestamp)
	}
}

func TestFileReadSameSecondOffsetCursor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nginx.log")
	body := `93.180.71.3 - - [17/May/2015:10:05:03 +0000] "GET /a HTTP/1.1" 200 1
93.180.71.3 - - [17/May/2015:10:05:03 +0000] "GET /b HTTP/1.1" 200 2
93.180.71.3 - - [17/May/2015:10:05:03 +0000] "GET /c HTTP/1.1" 200 3
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DARKFLARE_LOG_ROOT", dir)
	c, err := Open(mustJSON(t, Config{Path: path}))
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2015, 5, 17, 10, 5, 3, 0, time.UTC)
	recs, err := c.Read(context.Background(), connectors.Window{
		From:        from,
		To:          from.Add(time.Hour),
		Limit:       2,
		AfterOffset: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].Offset != 2 || recs[1].Offset != 3 {
		t.Fatalf("want remaining same-second lines after offset 1, got %+v", recs)
	}
}

func TestFileRejectsPathOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.log")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DARKFLARE_LOG_ROOT", root)
	if _, err := Open(mustJSON(t, Config{Path: outside})); err == nil {
		t.Fatal("path outside the log root was accepted")
	}

	link := filepath.Join(root, "escape.log")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(mustJSON(t, Config{Path: link})); err == nil {
		t.Fatal("symlink out of the log root was accepted")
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
