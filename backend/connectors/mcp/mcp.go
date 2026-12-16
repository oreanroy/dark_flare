package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/internal/outbound"
)

func init() {
	connectors.Register("mcp", Open)
}

type Config struct {
	URL     string            `json:"url"`
	Tool    string            `json:"tool"`
	Backend string            `json:"backend"`
	Headers map[string]string `json:"headers,omitempty"`
}

type Connector struct {
	cfg  Config
	http *http.Client
}

func Open(raw json.RawMessage) (connectors.Connector, error) {
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.URL == "" {
		return nil, fmt.Errorf("mcp connector: url is required")
	}
	if err := outbound.CheckShape(cfg.URL); err != nil {
		return nil, fmt.Errorf("mcp connector: %w", err)
	}
	if cfg.Tool == "" {
		cfg.Tool = "query_logs"
	}
	return &Connector{cfg: cfg, http: outbound.Client(30 * time.Second)}, nil
}

func (c *Connector) Kind() string { return "mcp" }

func (c *Connector) Close() error { return nil }

func (c *Connector) Read(ctx context.Context, window connectors.Window) ([]connectors.Record, error) {
	from := window.From
	if from.IsZero() {
		from = time.Unix(0, 0).UTC()
	}
	to := window.To
	if to.IsZero() {
		to = time.Now().UTC()
	}
	args := map[string]any{
		"from":    from.UTC().Format(time.RFC3339Nano),
		"to":      to.UTC().Format(time.RFC3339Nano),
		"backend": c.cfg.Backend,
		"limit":   window.Limit,
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      c.cfg.Tool,
			"arguments": args,
		},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	extra, err := safeHeaders(c.cfg.Headers)
	if err != nil {
		return nil, err
	}
	for k, values := range extra {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mcp %s: %s", resp.Status, truncate(string(raw), 300))
	}
	return parseMCPResult(raw, window, c.cfg.Backend)
}

func parseMCPResult(raw []byte, window connectors.Window, backend string) ([]connectors.Record, error) {
	var envelope struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("mcp: %s", envelope.Error.Message)
	}

	var records []connectors.Record
	if recs, ok := decodeRecords(envelope.Result); ok {
		records = recs
	} else {
		var tool struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(envelope.Result, &tool); err != nil {
			return nil, err
		}
		for _, part := range tool.Content {
			if part.Type != "" && part.Type != "text" {
				continue
			}
			if recs, ok := decodeRecords([]byte(part.Text)); ok {
				records = append(records, recs...)
				continue
			}
			for _, line := range splitLines(part.Text) {
				records = append(records, connectors.Record{Line: line, Source: "mcp:" + backend})
			}
		}
	}

	var out []connectors.Record
	for _, rec := range records {
		if rec.Source == "" {
			rec.Source = "mcp:" + backend
		}
		if rec.Timestamp.IsZero() || window.Accept(rec) {
			out = append(out, rec)
		}
		if window.Capped(len(out)) {
			break
		}
	}
	return out, nil
}

func decodeRecords(raw []byte) ([]connectors.Record, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, false
	}
	var recs []connectors.Record
	if err := json.Unmarshal(raw, &recs); err == nil && len(recs) > 0 {
		return recs, true
	}
	var wrapped struct {
		Records []connectors.Record `json:"records"`
		Lines   []string            `json:"lines"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		return nil, false
	}
	if len(wrapped.Records) > 0 {
		return wrapped.Records, true
	}
	if len(wrapped.Lines) > 0 {
		out := make([]connectors.Record, 0, len(wrapped.Lines))
		for _, line := range wrapped.Lines {
			out = append(out, connectors.Record{Line: line})
		}
		return out, true
	}
	return nil, false
}

func splitLines(s string) []string {
	var lines []string
	for _, line := range bytes.Split([]byte(s), []byte("\n")) {
		t := bytes.TrimSpace(line)
		if len(t) == 0 {
			continue
		}
		lines = append(lines, string(t))
	}
	return lines
}

var blockedHeader = map[string]bool{
	"Host": true, "Authorization": true, "Cookie": true,
	"Content-Length": true, "Transfer-Encoding": true, "Connection": true,
	"Proxy-Authorization": true, "X-Grafana-Service-Account-Token": true,
}

func safeHeaders(in map[string]string) (http.Header, error) {
	out := make(http.Header, len(in))
	for k, v := range in {
		if strings.ContainsAny(k, "\r\n") || strings.ContainsAny(v, "\r\n") {
			return nil, fmt.Errorf("mcp connector: invalid header")
		}
		ck := http.CanonicalHeaderKey(strings.TrimSpace(k))
		if ck == "" || blockedHeader[ck] {
			continue
		}
		out.Set(ck, v)
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
