package grafana

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/internal/outbound"
)

func init() {
	connectors.Register("grafana_mcp", Open)
}

type Config struct {
	MCPURL        string `json:"mcp_url"`
	GrafanaURL    string `json:"grafana_url,omitempty"`
	Token         string `json:"token"`
	DashboardUID  string `json:"dashboard_uid"`
	DashboardName string `json:"dashboard_title,omitempty"`
}

type Connector struct {
	cfg Config
}

type Dashboard struct {
	UID    string `json:"uid"`
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
	Folder string `json:"folder,omitempty"`
}

func Open(raw json.RawMessage) (connectors.Connector, error) {
	var cfg Config
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(cfg.MCPURL) == "" {
		return nil, fmt.Errorf("grafana mcp: url is required")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, fmt.Errorf("grafana mcp: token is required")
	}
	if strings.TrimSpace(cfg.DashboardUID) == "" {
		return nil, fmt.Errorf("grafana mcp: dashboard uid is required")
	}
	if err := outbound.CheckShape(cfg.MCPURL); err != nil {
		return nil, fmt.Errorf("grafana mcp: %w", err)
	}
	if cfg.GrafanaURL != "" {
		if err := outbound.CheckShape(cfg.GrafanaURL); err != nil {
			return nil, fmt.Errorf("grafana mcp: %w", err)
		}
	}
	return &Connector{cfg: cfg}, nil
}

func (c *Connector) Kind() string { return "grafana_mcp" }

func (c *Connector) Close() error { return nil }

func (c *Connector) Read(ctx context.Context, window connectors.Window) ([]connectors.Record, error) {
	return readDashboard(ctx, c.cfg, window)
}

// SearchDashboards lists dashboards through the Grafana MCP search_dashboards tool.
func SearchDashboards(ctx context.Context, cfg Config, query string) ([]Dashboard, error) {
	if strings.TrimSpace(cfg.MCPURL) == "" || strings.TrimSpace(cfg.Token) == "" {
		return nil, fmt.Errorf("grafana mcp: url and token are required")
	}
	client := newCallClient(cfg)
	var out []Dashboard
	for page := 1; page <= 3; page++ {
		raw, err := client.call(ctx, "search_dashboards", map[string]any{
			"query": query,
			"limit": 100,
			"page":  page,
		})
		if err != nil {
			return nil, err
		}
		batch, more, err := parseDashboards(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
		if !more {
			break
		}
	}
	return out, nil
}

func readDashboard(ctx context.Context, cfg Config, window connectors.Window) ([]connectors.Record, error) {
	from, to := windowBounds(window)
	client := newCallClient(cfg)
	raw, err := client.call(ctx, "get_dashboard_panel_queries", map[string]any{
		"uid": cfg.DashboardUID,
	})
	if err != nil {
		return nil, err
	}
	queries, err := parsePanelQueries(raw)
	if err != nil {
		return nil, err
	}
	logs := logQueries(queries)
	if len(logs) == 0 {
		return nil, fmt.Errorf("dashboard %s has no Loki log panels", cfg.DashboardUID)
	}
	limit := window.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	var records []connectors.Record
	for _, q := range logs {
		if window.Capped(len(records)) {
			break
		}
		body, err := client.call(ctx, "query_loki_logs", map[string]any{
			"datasourceUid": q.datasourceUID,
			"logql":         q.expr,
			"startRfc3339":  from.Format(time.RFC3339Nano),
			"endRfc3339":    to.Format(time.RFC3339Nano),
			"limit":         limit,
			"direction":     "forward",
		})
		if err != nil {
			return nil, err
		}
		lines, err := parseLogLines(body)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			rec := connectors.Record{
				Timestamp: line.ts,
				Line:      line.line,
				Source:    "grafana:" + cfg.DashboardUID,
				Meta: map[string]string{
					"dashboard": cfg.DashboardUID,
					"panel":     q.title,
				},
			}
			if !rec.Timestamp.IsZero() {
				rec.Offset = rec.Timestamp.UnixNano()
				if !window.Accept(rec) {
					continue
				}
			}
			records = append(records, rec)
			if window.Capped(len(records)) {
				break
			}
		}
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].Timestamp.Equal(records[j].Timestamp) {
			return records[i].Line < records[j].Line
		}
		return records[i].Timestamp.Before(records[j].Timestamp)
	})
	if window.Limit > 0 && len(records) > window.Limit {
		records = records[:window.Limit]
	}
	return records, nil
}

func windowBounds(window connectors.Window) (time.Time, time.Time) {
	from := window.From
	if from.IsZero() {
		from = time.Now().UTC().Add(-time.Hour)
	}
	to := window.To
	if to.IsZero() {
		to = time.Now().UTC()
	}
	return from.UTC(), to.UTC()
}

type logQuery struct {
	title         string
	expr          string
	datasourceUID string
}

type logLine struct {
	ts   time.Time
	line string
}

func logQueries(queries []panelQuery) []logQuery {
	var out []logQuery
	for _, q := range queries {
		expr := strings.TrimSpace(q.Processed)
		if expr == "" {
			expr = strings.TrimSpace(q.Query)
		}
		if expr == "" || strings.TrimSpace(q.DatasourceUID) == "" {
			continue
		}
		if !isLogDatasource(q.DatasourceType, expr) {
			continue
		}
		out = append(out, logQuery{title: q.Title, expr: expr, datasourceUID: q.DatasourceUID})
		if len(out) == 20 {
			break
		}
	}
	return out
}

func isLogDatasource(kind, expr string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch {
	case kind == "loki", strings.Contains(kind, "loki"), strings.Contains(kind, "victorialogs"), strings.Contains(kind, "victoria-logs"):
		return true
	case kind == "" && strings.HasPrefix(strings.TrimSpace(expr), "{"):
		return true
	default:
		return false
	}
}

type panelQuery struct {
	Title          string
	Query          string
	Processed      string
	DatasourceUID  string
	DatasourceType string
}

func parsePanelQueries(raw json.RawMessage) ([]panelQuery, error) {
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		var wrapped struct {
			Queries []map[string]any `json:"queries"`
			Panels  []map[string]any `json:"panels"`
		}
		if err2 := json.Unmarshal(raw, &wrapped); err2 != nil {
			return nil, fmt.Errorf("grafana mcp: panel queries: %w", err)
		}
		if len(wrapped.Queries) > 0 {
			list = wrapped.Queries
		} else {
			list = wrapped.Panels
		}
	}
	out := make([]panelQuery, 0, len(list))
	for _, item := range list {
		uid, kind := datasourceOf(item["datasource"])
		out = append(out, panelQuery{
			Title:          str(item["title"]),
			Query:          str(item["query"]),
			Processed:      str(item["processedQuery"]),
			DatasourceUID:  uid,
			DatasourceType: kind,
		})
	}
	return out, nil
}

func datasourceOf(v any) (uid, kind string) {
	switch d := v.(type) {
	case string:
		return d, d
	case map[string]any:
		return str(d["uid"]), str(d["type"])
	default:
		return "", ""
	}
}

type dashHit struct {
	UID         string `json:"uid"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	FolderTitle string `json:"folderTitle"`
}

func parseDashboards(raw json.RawMessage) ([]Dashboard, bool, error) {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err == nil {
		if rawHits, ok := probe["dashboards"]; ok {
			var hits []dashHit
			if string(rawHits) != "null" {
				if err := json.Unmarshal(rawHits, &hits); err != nil {
					return nil, false, fmt.Errorf("grafana mcp: dashboards: %w", err)
				}
			}
			var more bool
			if b, ok := probe["hasMore"]; ok {
				_ = json.Unmarshal(b, &more)
			}
			return mapHits(hits), more, nil
		}
	}
	var list []dashHit
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, false, fmt.Errorf("grafana mcp: unexpected dashboard payload")
	}
	return mapHits(list), false, nil
}

func mapHits(hits []dashHit) []Dashboard {
	out := make([]Dashboard, 0, len(hits))
	for _, hit := range hits {
		if hit.Type == "dash-folder" || hit.UID == "" {
			continue
		}
		out = append(out, Dashboard{
			UID:    hit.UID,
			Title:  hit.Title,
			URL:    hit.URL,
			Folder: hit.FolderTitle,
		})
	}
	return out
}

func parseLogLines(raw json.RawMessage) ([]logLine, error) {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	var lines []logLine
	collectLogLines(payload, &lines)
	return lines, nil
}

func collectLogLines(v any, out *[]logLine) {
	switch node := v.(type) {
	case map[string]any:
		if line := str(node["line"]); line != "" {
			if ts, ok := parseLogTime(node["timestamp"]); ok {
				*out = append(*out, logLine{ts: ts, line: line})
				return
			}
		}
		if values, ok := node["values"].([]any); ok {
			for _, pair := range values {
				row, ok := pair.([]any)
				if !ok || len(row) < 2 {
					continue
				}
				ts, ok := parseLogTime(row[0])
				if !ok {
					continue
				}
				line := str(row[1])
				if line == "" {
					continue
				}
				*out = append(*out, logLine{ts: ts, line: line})
			}
		}
		for _, key := range []string{"data", "streams", "result", "lines"} {
			if child, ok := node[key]; ok {
				collectLogLines(child, out)
			}
		}
	case []any:
		for _, item := range node {
			collectLogLines(item, out)
		}
	}
}

func parseLogTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case string:
		t = strings.TrimSpace(t)
		if t == "" {
			return time.Time{}, false
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z07:00"} {
			if ts, err := time.Parse(layout, t); err == nil {
				return ts.UTC(), true
			}
		}
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			return unixFlex(n), true
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return unixFlex(int64(f)), true
		}
	case float64:
		return unixFlex(int64(t)), true
	case json.Number:
		n, err := t.Int64()
		if err != nil {
			return time.Time{}, false
		}
		return unixFlex(n), true
	}
	return time.Time{}, false
}

func unixFlex(n int64) time.Time {
	switch {
	case n > 1e17:
		return time.Unix(0, n).UTC()
	case n > 1e14:
		return time.Unix(0, n*int64(time.Microsecond)).UTC()
	case n > 1e11:
		return time.UnixMilli(n).UTC()
	default:
		return time.Unix(n, 0).UTC()
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
