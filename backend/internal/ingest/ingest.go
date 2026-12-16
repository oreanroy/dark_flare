package ingest

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/connectors/file"
	_ "github.com/darkflare/backend/connectors/register"
	"github.com/darkflare/backend/internal/store"
)

type SampleRequest struct {
	From  time.Time
	To    time.Time
	Limit int
}

type SampleResult struct {
	Lines   []string            `json:"lines"`
	Records []connectors.Record `json:"records"`
	From    time.Time           `json:"from"`
	To      time.Time           `json:"to"`
	Kind    string              `json:"kind"`
}

func Sample(ctx context.Context, conn store.Connector, req SampleRequest) (SampleResult, error) {
	if req.Limit <= 0 {
		req.Limit = 100
	}
	if req.From.IsZero() {
		req.From = time.Now().UTC()
	}
	if req.To.IsZero() {
		req.To = req.From.Add(time.Hour)
	}
	window := connectors.Window{From: req.From, To: req.To, Limit: req.Limit}
	recs, err := ReadLogs(ctx, conn, window)
	if err != nil {
		return SampleResult{}, err
	}
	out := SampleResult{Kind: conn.Type, From: req.From, To: req.To, Records: recs}
	for _, r := range recs {
		out.Lines = append(out.Lines, r.Line)
	}
	if len(out.Lines) == 0 && (conn.Type == "file" || conn.Type == "logfile") {
		raw, _ := configJSON(conn)
		path := filePath(conn, raw)
		lines, err := headFile(path, req.Limit)
		if err != nil {
			return out, fmt.Errorf("no lines in window and file fallback failed: %w", err)
		}
		out.Lines = lines
		for _, line := range lines {
			out.Records = append(out.Records, connectors.Record{Line: line, Source: path})
		}
	}
	if len(out.Lines) == 0 {
		return out, fmt.Errorf("no log lines between %s and %s", req.From.Format(time.RFC3339), req.To.Format(time.RFC3339))
	}
	return out, nil
}

func configJSON(conn store.Connector) (json.RawMessage, error) {
	cfg := map[string]any{}
	if len(conn.Config) > 0 {
		_ = json.Unmarshal(conn.Config, &cfg)
	}
	switch conn.Type {
	case "file", "logfile":
		if _, ok := cfg["path"]; !ok && conn.LogSource != "" {
			cfg["path"] = conn.LogSource
		}
	case "kafka":
		if _, ok := cfg["topic"]; !ok && conn.LogSource != "" {
			cfg["topic"] = conn.LogSource
		}
	case "mcp":
		if _, ok := cfg["url"]; !ok && conn.LogSource != "" {
			cfg["url"] = conn.LogSource
		}
	case "grafana_mcp":
		if _, ok := cfg["dashboard_uid"]; !ok && conn.LogSource != "" {
			cfg["dashboard_uid"] = conn.LogSource
		}
	default:
		if _, ok := cfg["dsn"]; !ok && conn.LogSource != "" {
			cfg["dsn"] = conn.LogSource
		}
	}
	if conn.UserName != "" {
		if _, ok := cfg["user"]; !ok {
			cfg["user"] = conn.UserName
		}
	}
	if s, ok := cfg["brokers"].(string); ok {
		var brokers []string
		for _, part := range strings.Split(s, ",") {
			if p := strings.TrimSpace(part); p != "" {
				brokers = append(brokers, p)
			}
		}
		cfg["brokers"] = brokers
	}
	return json.Marshal(cfg)
}

// ReadLogs pulls connector records for a window. Unlike Sample, an empty window is not an error
// and file sources do not fall back to the head of the file.
func ReadLogs(ctx context.Context, conn store.Connector, window connectors.Window) ([]connectors.Record, error) {
	raw, err := configJSON(conn)
	if err != nil {
		return nil, err
	}
	c, err := connectors.Open(conn.Type, raw)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.Read(ctx, window)
}

func filePath(conn store.Connector, raw json.RawMessage) string {
	var cfg struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(raw, &cfg)
	if cfg.Path != "" {
		return cfg.Path
	}
	return conn.LogSource
}

func headFile(path string, n int) ([]string, error) {
	path, err := file.Confine(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		if text := sc.Text(); text != "" {
			lines = append(lines, text)
		}
		if len(lines) >= n {
			break
		}
	}
	return lines, sc.Err()
}
