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

func TestParsePanelURL(t *testing.T) {
	link, err := ParsePanelURL("https://grafana.example/d/edge/nginx-access?orgId=1&viewPanel=panel-4")
	if err != nil {
		t.Fatal(err)
	}
	if link.DashboardUID != "edge" || link.PanelID != "4" || link.GrafanaURL != "https://grafana.example" || link.Title != "nginx access" {
		t.Fatalf("%+v", link)
	}
	solo, err := ParsePanelURL("http://localhost:3000/d-solo/abc123/Edge?panelId=6")
	if err != nil {
		t.Fatal(err)
	}
	if solo.DashboardUID != "abc123" || solo.PanelID != "6" || solo.GrafanaURL != "http://localhost:3000" {
		t.Fatalf("%+v", solo)
	}
	if _, err := ParsePanelURL("https://grafana.example/d/edge/nginx"); err == nil {
		t.Fatal("expected a missing panel id to fail")
	}
}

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

func TestListLogPanels(t *testing.T) {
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
			writeResult(w, map[string]any{"protocolVersion": "2025-03-26"})
			return
		}
		writeTool(w, map[string]any{
			"dashboard": map[string]any{
				"uid": "edge",
				"panels": []any{
					map[string]any{
						"id": 2, "title": "Nginx", "type": "logs",
						"datasource": map[string]any{"uid": "loki-1", "type": "loki"},
						"targets":    []any{map[string]any{"expr": `{job="nginx"}`}},
					},
					map[string]any{
						"id": 3, "title": "Traffic", "type": "row",
						"panels": []any{map[string]any{
							"id": 4, "title": "Nested", "type": "logs",
							"targets": []any{map[string]any{
								"expr":       `{job="edge"}`,
								"datasource": map[string]any{"uid": "loki-1", "type": "loki"},
							}},
						}},
					},
					map[string]any{
						"id": 5, "title": "Rate", "type": "timeseries",
						"datasource": map[string]any{"uid": "prom", "type": "prometheus"},
						"targets":    []any{map[string]any{"expr": "rate(http_requests_total[5m])"}},
					},
					map[string]any{
						"id": 6, "title": "ClickHouse logs", "type": "logs",
						"datasource": map[string]any{"uid": "ch-1", "type": "grafana-clickhouse-datasource"},
						"targets": []any{map[string]any{
							"rawSql": "SELECT Timestamp, Body FROM otel_logs WHERE $__timeFilter(Timestamp)",
						}},
					},
					map[string]any{
						"id": 7, "title": "ClickHouse count", "type": "stat",
						"datasource": map[string]any{"uid": "ch-1", "type": "grafana-clickhouse-datasource"},
						"targets":    []any{map[string]any{"rawSql": "SELECT count() FROM metrics"}},
					},
				},
			},
		})
	}))
	t.Cleanup(srv.Close)
	panels, err := ListLogPanels(context.Background(), Config{MCPURL: srv.URL}, "edge")
	if err != nil {
		t.Fatal(err)
	}
	if len(panels) != 3 || panels[0].ID != 2 || panels[1].ID != 4 || panels[2].ID != 6 || panels[2].Title != "ClickHouse logs" {
		t.Fatalf("%+v", panels)
	}
}

func TestReadClickHousePanel(t *testing.T) {
	var sawSQL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Method != "tools/call" {
			if req.Method == "notifications/initialized" {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			writeResult(w, map[string]any{"protocolVersion": "2025-03-26"})
			return
		}
		switch req.Params.Name {
		case "get_dashboard_panel_queries":
			writeTool(w, []map[string]any{{
				"title": "ClickHouse logs",
				"query": "",
				"target": map[string]any{
					"rawSql": "SELECT Timestamp, Body FROM otel_logs",
				},
				"datasource": map[string]any{"uid": "ch-1", "type": "grafana-clickhouse-datasource"},
			}})
		case "query_clickhouse":
			sawSQL, _ = req.Params.Arguments["query"].(string)
			writeTool(w, map[string]any{
				"columns": []string{"Timestamp", "Body"},
				"rows": []map[string]any{{
					"Timestamp": "2015-05-17 09:05:01",
					"Body":      "GET /login",
				}},
			})
		default:
			http.Error(w, "unknown tool "+req.Params.Name, http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := Open(mustJSON(t, Config{MCPURL: srv.URL, DashboardUID: "edge", PanelID: "6", PanelTitle: "ClickHouse logs"}))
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
	if sawSQL != "SELECT Timestamp, Body FROM otel_logs" || len(recs) != 1 || recs[0].Line != "GET /login" || recs[0].Timestamp.IsZero() {
		t.Fatalf("sql %q recs %+v", sawSQL, recs)
	}
}

func TestReadSelectedPanel(t *testing.T) {
	var sawPanel bool
	var lokiCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Method != "tools/call" {
			if req.Method == "notifications/initialized" {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			writeResult(w, map[string]any{"protocolVersion": "2025-03-26"})
			return
		}
		switch req.Params.Name {
		case "get_dashboard_panel_queries":
			id, _ := req.Params.Arguments["panelId"].(float64)
			sawPanel = id == 4
			if !sawPanel {
				writeTool(w, []map[string]any{
					{"title": "Nginx", "query": `{job="nginx"}`, "datasource": map[string]any{"uid": "loki-1", "type": "loki"}},
					{"title": "Nested", "query": `{job="edge"}`, "datasource": map[string]any{"uid": "loki-1", "type": "loki"}},
				})
				return
			}
			writeTool(w, []map[string]any{
				{"title": "Nested", "query": `{job="edge"}`, "datasource": map[string]any{"uid": "loki-1", "type": "loki"}},
			})
		case "query_loki_logs":
			lokiCalls++
			expr, _ := req.Params.Arguments["logql"].(string)
			if expr != `{job="edge"}` {
				http.Error(w, "wrong query", http.StatusBadRequest)
				return
			}
			writeTool(w, map[string]any{
				"data": []map[string]any{{"timestamp": "2015-05-17T09:05:01Z", "line": "GET /edge"}},
			})
		default:
			http.Error(w, "unknown tool", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := Open(mustJSON(t, Config{MCPURL: srv.URL, DashboardUID: "edge", PanelID: "4", PanelTitle: "Nested"}))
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
	if !sawPanel || lokiCalls != 1 || len(recs) != 1 || recs[0].Line != "GET /edge" || recs[0].Meta["panel_id"] != "4" {
		t.Fatalf("panel %v calls %d recs %+v", sawPanel, lokiCalls, recs)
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
