package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/darkflare/backend/connectors"
)

func TestMCPReadJSONRecords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"records": []map[string]any{{
					"timestamp": time.Date(2015, 5, 17, 9, 0, 0, 0, time.UTC),
					"line":      "GET /b",
				}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	c, err := Open(mustJSON(t, Config{URL: srv.URL, Backend: "clickhouse"}))
	if err != nil {
		t.Fatal(err)
	}
	recs, err := c.Read(context.Background(), connectors.Window{
		From: time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC),
		To:   time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Line != "GET /b" {
		t.Fatalf("%+v", recs)
	}
}

func TestMCPRejectsPrivateURL(t *testing.T) {
	for _, raw := range []string{
		"http://169.254.169.254/latest",
		"http://10.1.2.3/mcp",
		"file:///etc/passwd",
	} {
		if _, err := Open(mustJSON(t, Config{URL: raw})); err == nil {
			t.Fatalf("%s was accepted", raw)
		}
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
