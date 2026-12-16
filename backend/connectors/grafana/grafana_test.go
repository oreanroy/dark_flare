package grafana

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/darkflare/backend/connectors"
)

func TestReadDashboardLogs(t *testing.T) {
	var sawToken, sawURL bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Grafana-Service-Account-Token") == "glsa_secret" {
			sawToken = true
		}
		if r.Header.Get("X-Grafana-URL") == "https://grafana.example" {
			sawURL = true
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sess-1")
			writeResult(w, map[string]any{"protocolVersion": "2025-03-26"})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			switch req.Params.Name {
			case "get_dashboard_panel_queries":
				writeTool(w, []map[string]any{
					{
						"title":      "Rate",
						"query":      "rate(http_requests_total[5m])",
						"datasource": map[string]any{"uid": "prom", "type": "prometheus"},
					},
					{
						"title":          "Nginx",
						"query":          `{job="nginx"}`,
						"processedQuery": `{job="nginx"}`,
						"datasource":     map[string]any{"uid": "loki-1", "type": "loki"},
					},
				})
			case "query_loki_logs":
				writeTool(w, map[string]any{
					"data": []map[string]any{{
						"timestamp": "2015-05-17T09:05:01Z",
						"line":      "GET /login",
					}},
				})
			default:
				http.Error(w, "unknown tool", http.StatusBadRequest)
			}
		default:
			http.Error(w, "unknown method", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := Open(mustJSON(t, Config{
		MCPURL:       srv.URL,
		GrafanaURL:   "https://grafana.example",
		Token:        "glsa_secret",
		DashboardUID: "edge",
	}))
	if err != nil {
		t.Fatal(err)
	}
	recs, err := c.Read(context.Background(), connectors.Window{
		From: time.Date(2015, 5, 17, 9, 0, 0, 0, time.UTC),
		To:   time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawToken || !sawURL {
		t.Fatalf("token header %v url header %v", sawToken, sawURL)
	}
	if len(recs) != 1 || recs[0].Line != "GET /login" || recs[0].Source != "grafana:edge" {
		t.Fatalf("%+v", recs)
	}
}

func TestSearchDashboards(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		switch req.Method {
		case "initialize":
			writeResult(w, map[string]any{"protocolVersion": "2025-03-26"})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"result": map[string]any{
					"content": []map[string]any{{
						"type": "text",
						"text": `{"dashboards":[{"uid":"edge","title":"Edge nginx","folderTitle":"Ops","type":"dash-db"},{"uid":"f","title":"Folder","type":"dash-folder"}],"hasMore":false}`,
					}},
				},
			})
			_, _ = w.Write([]byte("event: message\ndata: " + string(payload) + "\n\n"))
		default:
			http.Error(w, "unknown", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)

	items, err := SearchDashboards(context.Background(), Config{MCPURL: srv.URL, Token: "glsa_secret"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].UID != "edge" || items[0].Folder != "Ops" {
		t.Fatalf("%+v", items)
	}
}

func TestOpenWithoutToken(t *testing.T) {
	var sawToken bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Grafana-Service-Account-Token") != "" {
			sawToken = true
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Method != "tools/call" {
			if req.Method == "notifications/initialized" {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			writeResult(w, map[string]any{"ok": true})
			return
		}
		if req.Params.Name == "query_loki_logs" {
			writeTool(w, map[string]any{
				"data": []map[string]any{{"timestamp": "2015-05-17T09:05:01Z", "line": "GET /login"}},
			})
			return
		}
		writeTool(w, []map[string]any{{
			"title":          "Nginx",
			"query":          `{job="nginx"}`,
			"datasource":     map[string]any{"uid": "loki-1", "type": "loki"},
			"processedQuery": `{job="nginx"}`,
		}})
	}))
	t.Cleanup(srv.Close)
	c, err := Open(mustJSON(t, Config{MCPURL: srv.URL, DashboardUID: "edge"}))
	if err != nil {
		t.Fatal(err)
	}
	recs, err := c.Read(context.Background(), connectors.Window{
		From: time.Date(2015, 5, 17, 9, 0, 0, 0, time.UTC),
		To:   time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if sawToken || len(recs) != 1 {
		t.Fatalf("token header %v recs %+v", sawToken, recs)
	}
}

func TestDashboardWithoutLokiPanels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Method != "tools/call" {
			if req.Method == "notifications/initialized" {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			writeResult(w, map[string]any{"ok": true})
			return
		}
		writeTool(w, []map[string]any{{
			"title":      "Up",
			"query":      "up",
			"datasource": map[string]any{"uid": "prom", "type": "prometheus"},
		}})
	}))
	t.Cleanup(srv.Close)
	c, err := Open(mustJSON(t, Config{MCPURL: srv.URL, Token: "t", DashboardUID: "d"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(context.Background(), connectors.Window{}); err == nil {
		t.Fatal("expected missing loki panels to fail")
	}
}

func writeResult(w http.ResponseWriter, result any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
}

func writeTool(w http.ResponseWriter, payload any) {
	text, _ := json.Marshal(payload)
	writeResult(w, map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(text)}},
	})
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
