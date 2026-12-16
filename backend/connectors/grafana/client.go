package grafana

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/outbound"
)

type callClient struct {
	cfg     Config
	http    *http.Client
	session string
	nextID  int
	ready   bool
}

func newCallClient(cfg Config) *callClient {
	return &callClient{
		cfg:  cfg,
		http: outbound.Client(45 * time.Second),
	}
}

func (c *callClient) call(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	if err := c.ensureSession(ctx); err != nil {
		return nil, err
	}
	raw, err := c.rpc(ctx, "tools/call", map[string]any{
		"name":      tool,
		"arguments": args,
	})
	if err != nil {
		return nil, err
	}
	return decodeTool(raw)
}

func (c *callClient) ensureSession(ctx context.Context) error {
	if c.ready {
		return nil
	}
	if _, err := c.rpc(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "darkflare", "version": "0.1"},
	}); err != nil {
		return err
	}
	_, _, _ = c.post(ctx, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	c.ready = true
	return nil
}

func (c *callClient) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.nextID++
	body, hdr, err := c.post(ctx, map[string]any{
		"jsonrpc": "2.0",
		"id":      c.nextID,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}
	if sid := hdr.Get("Mcp-Session-Id"); sid != "" {
		c.session = sid
	}
	return parseRPC(body, hdr.Get("Content-Type"))
}

func (c *callClient) post(ctx context.Context, payload any) ([]byte, http.Header, error) {
	if strings.TrimSpace(c.cfg.MCPURL) == "" {
		return nil, nil, fmt.Errorf("grafana mcp: url is required")
	}
	if err := outbound.CheckShape(c.cfg.MCPURL); err != nil {
		return nil, nil, fmt.Errorf("grafana mcp: %w", err)
	}
	if c.cfg.GrafanaURL != "" {
		if err := outbound.CheckShape(c.cfg.GrafanaURL); err != nil {
			return nil, nil, fmt.Errorf("grafana mcp: %w", err)
		}
	}
	if strings.TrimSpace(c.cfg.Token) == "" {
		return nil, nil, fmt.Errorf("grafana mcp: token is required")
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.MCPURL, bytes.NewReader(buf))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-03-26")
	req.Header.Set("X-Grafana-Service-Account-Token", c.cfg.Token)
	if c.cfg.GrafanaURL != "" {
		req.Header.Set("X-Grafana-URL", c.cfg.GrafanaURL)
	}
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.Header, fmt.Errorf("grafana mcp %s: %s", resp.Status, truncate(string(raw), 300))
	}
	return raw, resp.Header, nil
}

func parseRPC(body []byte, contentType string) (json.RawMessage, error) {
	payload := body
	if strings.Contains(strings.ToLower(contentType), "text/event-stream") || bytes.Contains(body, []byte("data:")) && !json.Valid(bytes.TrimSpace(body)) {
		payload = lastSSEData(body)
	}
	payload = bytes.TrimSpace(payload)
	if len(payload) == 0 {
		return nil, fmt.Errorf("grafana mcp: empty response")
	}
	var envelope struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return nil, fmt.Errorf("grafana mcp: %w", err)
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("grafana mcp: %s", envelope.Error.Message)
	}
	if len(envelope.Result) == 0 {
		return nil, fmt.Errorf("grafana mcp: response has no result")
	}
	return envelope.Result, nil
}

func lastSSEData(body []byte) []byte {
	var last []byte
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) {
			continue
		}
		last = data
	}
	return last
}

func decodeTool(result json.RawMessage) (json.RawMessage, error) {
	var env struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(result, &env); err != nil {
		return result, nil
	}
	if len(env.Content) == 0 {
		return result, nil
	}
	var text string
	for _, part := range env.Content {
		if part.Type != "" && part.Type != "text" {
			continue
		}
		if strings.TrimSpace(part.Text) != "" {
			text = part.Text
			break
		}
	}
	text = strings.TrimSpace(text)
	if env.IsError {
		if text == "" {
			text = "tool call failed"
		}
		return nil, fmt.Errorf("grafana mcp: %s", truncate(text, 300))
	}
	if text == "" {
		return result, nil
	}
	if json.Valid([]byte(text)) {
		return json.RawMessage(text), nil
	}
	return result, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
