package grafana

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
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
	PanelID       string `json:"panel_id,omitempty"`
	PanelTitle    string `json:"panel_title,omitempty"`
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

// PanelLink is a Grafana dashboard panel identified by its share URL.
type PanelLink struct {
	DashboardUID string
	PanelID      string
	GrafanaURL   string
	Title        string
}

// ParsePanelURL reads a dashboard UID and panel id from a Grafana panel link.
// The link looks like https://grafana.example/d/<uid>/<slug>?viewPanel=4
func ParsePanelURL(raw string) (PanelLink, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return PanelLink{}, fmt.Errorf("panel url is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return PanelLink{}, fmt.Errorf("panel url must be an http(s) Grafana link")
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	uid := ""
	slug := ""
	for i, part := range parts {
		if part != "d" && part != "d-solo" {
			continue
		}
		if i+1 < len(parts) {
			uid = parts[i+1]
		}
		if i+2 < len(parts) {
			slug = parts[i+2]
		}
		break
	}
	if uid == "" {
		return PanelLink{}, fmt.Errorf("panel url needs a dashboard path like /d/<uid>")
	}
	panel := ""
	for _, key := range []string{"viewPanel", "editPanel", "panelId"} {
		if value := strings.TrimSpace(parsed.Query().Get(key)); value != "" {
			panel = value
			break
		}
	}
	if strings.HasPrefix(strings.ToLower(panel), "panel-") {
		panel = panel[len("panel-"):]
	}
	id, err := strconv.Atoi(panel)
	if err != nil || id <= 0 {
		return PanelLink{}, fmt.Errorf("panel url needs viewPanel or panelId")
	}
	title := ""
	if slug != "" {
		title = strings.TrimSpace(strings.ReplaceAll(slug, "-", " "))
	}
	return PanelLink{
		DashboardUID: uid,
		PanelID:      strconv.Itoa(id),
		GrafanaURL:   parsed.Scheme + "://" + parsed.Host,
		Title:        title,
	}, nil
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
	if strings.TrimSpace(cfg.MCPURL) == "" {
		return nil, fmt.Errorf("grafana mcp: url is required")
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

// LogPanel is one Loki panel that can be used as a log source.
type LogPanel struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Query string `json:"query,omitempty"`
}

// ListLogPanels returns Loki panels on a dashboard, including panels nested in rows.
func ListLogPanels(ctx context.Context, cfg Config, dashboardUID string) ([]LogPanel, error) {
	if strings.TrimSpace(cfg.MCPURL) == "" {
		return nil, fmt.Errorf("grafana mcp: url is required")
	}
	dashboardUID = strings.TrimSpace(dashboardUID)
	if dashboardUID == "" {
		return nil, fmt.Errorf("grafana mcp: dashboard uid is required")
	}
	client := newCallClient(cfg)
	raw, err := client.call(ctx, "get_dashboard_by_uid", map[string]any{"uid": dashboardUID})
	if err != nil {
		return nil, err
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("grafana mcp: dashboard: %w", err)
	}
	var panels []LogPanel
	collectLogPanels(payload, &panels)
	return panels, nil
}

func readDashboard(ctx context.Context, cfg Config, window connectors.Window) ([]connectors.Record, error) {
	from, to := windowBounds(window)
	client := newCallClient(cfg)
	args := map[string]any{"uid": cfg.DashboardUID}
	panelID, panelSet := panelIDOf(cfg.PanelID)
	if panelSet {
		args["panelId"] = panelID
	}
	raw, err := client.call(ctx, "get_dashboard_panel_queries", args)
	if err != nil {
		return nil, err
	}
	queries, err := parsePanelQueries(raw)
	if err != nil {
		return nil, err
	}
	queries = selectPanelQueries(queries, cfg.PanelTitle, panelSet)
	logs := logQueries(queries, panelSet)
	if len(logs) == 0 {
		if panelSet {
			name := strings.TrimSpace(cfg.PanelTitle)
			if name == "" {
				name = cfg.PanelID
			}
			return nil, fmt.Errorf("panel %s has no log queries", name)
		}
		return nil, fmt.Errorf("dashboard %s has no log panels", cfg.DashboardUID)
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
		var body json.RawMessage
		var err error
		if isClickHouse(q.kind) {
			body, err = client.call(ctx, "query_clickhouse", map[string]any{
				"datasourceUid": q.datasourceUID,
				"query":         q.expr,
				"start":         from.Format(time.RFC3339Nano),
				"end":           to.Format(time.RFC3339Nano),
				"limit":         limit,
			})
		} else {
			body, err = client.call(ctx, "query_loki_logs", map[string]any{
				"datasourceUid": q.datasourceUID,
				"logql":         q.expr,
				"startRfc3339":  from.Format(time.RFC3339Nano),
				"endRfc3339":    to.Format(time.RFC3339Nano),
				"limit":         limit,
				"direction":     "forward",
			})
		}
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
					"panel_id":  strings.TrimSpace(cfg.PanelID),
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
	kind          string
}

type logLine struct {
	ts   time.Time
	line string
}

func selectPanelQueries(queries []panelQuery, title string, panelSet bool) []panelQuery {
	title = strings.TrimSpace(title)
	if !panelSet || title == "" {
		return queries
	}
	var matched []panelQuery
	titles := map[string]struct{}{}
	for _, q := range queries {
		titles[q.Title] = struct{}{}
		if q.Title == title {
			matched = append(matched, q)
		}
	}
	if len(titles) <= 1 || len(matched) == 0 {
		return queries
	}
	return matched
}

func collectLogPanels(v any, out *[]LogPanel) {
	switch node := v.(type) {
	case map[string]any:
		if dash, ok := node["dashboard"]; ok {
			collectLogPanels(dash, out)
		}
		if panels, ok := node["panels"].([]any); ok {
			for _, panel := range panels {
				collectLogPanels(panel, out)
			}
		}
		if panel, ok := logPanelOf(node); ok {
			*out = append(*out, panel)
		}
	case []any:
		for _, item := range node {
			collectLogPanels(item, out)
		}
	}
}

func logPanelOf(panel map[string]any) (LogPanel, bool) {
	if strings.EqualFold(str(panel["type"]), "row") {
		return LogPanel{}, false
	}
	id, ok := panelIDOf(panel["id"])
	if !ok {
		return LogPanel{}, false
	}
	targets, _ := panel["targets"].([]any)
	var query string
	for _, item := range targets {
		target, ok := item.(map[string]any)
		if !ok {
			continue
		}
		expr := queryText(target)
		_, kind := datasourceOf(target["datasource"])
		if kind == "" {
			_, kind = datasourceOf(panel["datasource"])
		}
		if expr == "" || !acceptLogQuery(kind, expr, strings.EqualFold(str(panel["type"]), "logs")) {
			continue
		}
		query = expr
		break
	}
	if query == "" {
		return LogPanel{}, false
	}
	title := strings.TrimSpace(str(panel["title"]))
	if title == "" {
		title = fmt.Sprintf("Panel %d", id)
	}
	return LogPanel{ID: id, Title: title, Query: query}, true
}

func panelIDOf(v any) (int, bool) {
	switch n := v.(type) {
	case string:
		n = strings.TrimSpace(n)
		if n == "" {
			return 0, false
		}
		id, err := strconv.Atoi(n)
		if err != nil || id <= 0 {
			return 0, false
		}
		return id, true
	case float64:
		if n != float64(int(n)) || int(n) <= 0 {
			return 0, false
		}
		return int(n), true
	case int:
		if n <= 0 {
			return 0, false
		}
		return n, true
	case json.Number:
		id, err := n.Int64()
		if err != nil || id <= 0 {
			return 0, false
		}
		return int(id), true
	default:
		return 0, false
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func logQueries(queries []panelQuery, panelSet bool) []logQuery {
	var out []logQuery
	for _, q := range queries {
		expr := strings.TrimSpace(q.Processed)
		if expr == "" {
			expr = strings.TrimSpace(q.Query)
		}
		if expr == "" || strings.TrimSpace(q.DatasourceUID) == "" {
			continue
		}
		if !acceptLogQuery(q.DatasourceType, expr, panelSet) {
			continue
		}
		out = append(out, logQuery{title: q.Title, expr: expr, datasourceUID: q.DatasourceUID, kind: q.DatasourceType})
		if len(out) == 20 {
			break
		}
	}
	return out
}

func queryText(target map[string]any) string {
	return firstNonEmpty(str(target["expr"]), str(target["query"]), str(target["logql"]), str(target["rawSql"]))
}

func acceptLogQuery(kind, expr string, selected bool) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	expr = strings.TrimSpace(expr)
	switch {
	case kind == "loki" || strings.Contains(kind, "loki") || strings.Contains(kind, "victorialogs") || strings.Contains(kind, "victoria-logs"):
		return true
	case kind == "" && strings.HasPrefix(expr, "{"):
		return true
	case isClickHouse(kind) && expr != "":
		return selected || isLogSQL(expr)
	default:
		return false
	}
}

func isClickHouse(kind string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(kind)), "clickhouse")
}

func isLogSQL(expr string) bool {
	q := strings.ToLower(expr)
	for _, needle := range []string{"body", "message", "otel_logs", "log_line", "logline", " from logs", " from log"} {
		if strings.Contains(q, needle) {
			return true
		}
	}
	return false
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
		query := str(item["query"])
		if strings.TrimSpace(query) == "" {
			if target, ok := item["target"].(map[string]any); ok {
				query = queryText(target)
			}
		}
		out = append(out, panelQuery{
			Title:          str(item["title"]),
			Query:          query,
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
		if rows, ok := node["rows"].([]any); ok {
			for _, row := range rows {
				rec, ok := row.(map[string]any)
				if !ok {
					continue
				}
				line, ts, ok := rowLog(rec)
				if !ok {
					continue
				}
				*out = append(*out, logLine{ts: ts, line: line})
			}
			return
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

func rowLog(row map[string]any) (string, time.Time, bool) {
	var ts time.Time
	for _, key := range []string{"timestamp", "ts", "time", "datetime", "date", "observed_timestamp"} {
		if v, ok := lookupFold(row, key); ok {
			if parsed, ok := parseLogTime(v); ok {
				ts = parsed
				break
			}
		}
	}
	for _, key := range []string{"body", "message", "log", "line", "raw", "content", "log_line", "logline"} {
		if v, ok := lookupFold(row, key); ok {
			if text := stringify(v); text != "" {
				return text, ts, true
			}
		}
	}
	if len(row) == 0 {
		return "", time.Time{}, false
	}
	keys := make([]string, 0, len(row))
	for key := range row {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if text := stringify(row[key]); text != "" {
			parts = append(parts, key+"="+text)
		}
	}
	if len(parts) == 0 {
		return "", time.Time{}, false
	}
	return strings.Join(parts, " "), ts, true
}

func lookupFold(row map[string]any, name string) (any, bool) {
	for key, value := range row {
		if strings.EqualFold(key, name) {
			return value, true
		}
	}
	return nil, false
}

func stringify(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	case nil:
		return ""
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func parseLogTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case string:
		t = strings.TrimSpace(t)
		if t == "" {
			return time.Time{}, false
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z07:00", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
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
