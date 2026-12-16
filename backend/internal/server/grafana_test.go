package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/secret"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

func TestGrafanaTokenReuseAndDashboardOnboard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBox(box); err != nil {
		t.Fatal(err)
	}
	srv := New(st, config.Config{})

	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Grafana-Service-Account-Token") != "glsa_secret" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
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
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			text := `{"dashboards":[{"uid":"edge","title":"Edge nginx","folderTitle":"Ops","type":"dash-db"}],"hasMore":false}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": text}},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"result":  map[string]any{"protocolVersion": "2025-03-26"},
			})
		}
	}))
	t.Cleanup(mcp.Close)

	created := postJSON(t, srv, "/api/v1/grafana/tokens", `{
		"name":"prod",
		"mcp_url":"`+mcp.URL+`",
		"grafana_url":"https://grafana.example",
		"token":"glsa_secret"
	}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create token status=%d body=%s", created.Code, created.Body.String())
	}
	if strings.Contains(created.Body.String(), "glsa_secret") {
		t.Fatalf("token leaked: %s", created.Body.String())
	}
	var tokenBody struct {
		Data store.GrafanaToken `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &tokenBody); err != nil {
		t.Fatal(err)
	}
	tokenID := tokenBody.Data.ID

	listed := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/api/v1/grafana/tokens", nil))
	if listed.Code != http.StatusOK || strings.Contains(listed.Body.String(), "glsa_secret") || strings.Contains(listed.Body.String(), "enc:v1:") {
		t.Fatalf("list status=%d body=%s", listed.Code, listed.Body.String())
	}

	boards := postJSON(t, srv, "/api/v1/grafana/dashboards", `{"token_id":"`+tokenID+`"}`)
	if boards.Code != http.StatusOK || !strings.Contains(boards.Body.String(), "Edge nginx") {
		t.Fatalf("dashboards status=%d body=%s", boards.Code, boards.Body.String())
	}

	appBody := `{
		"name":"edge","type":"web_server","subtype":"nginx",
		"connector":{"type":"grafana_mcp","token_id":"` + tokenID + `","dashboard_uid":"edge","dashboard_title":"Edge nginx"}
	}`
	first := postJSON(t, srv, "/api/v1/applications", appBody)
	if first.Code != http.StatusCreated {
		t.Fatalf("app status=%d body=%s", first.Code, first.Body.String())
	}
	if strings.Contains(first.Body.String(), "glsa_secret") {
		t.Fatalf("app leaked token: %s", first.Body.String())
	}
	second := postJSON(t, srv, "/api/v1/applications", `{
		"name":"edge-2","type":"web_server","subtype":"nginx",
		"connector":{"type":"grafana_mcp","token_id":"`+tokenID+`","dashboard_uid":"api","dashboard_title":"API"}
	}`)
	if second.Code != http.StatusCreated {
		t.Fatalf("second status=%d body=%s", second.Code, second.Body.String())
	}

	got, err := st.GetGrafanaToken(tokenID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != "glsa_secret" {
		t.Fatalf("decrypted %q", got.Token)
	}

	openMCP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Grafana-Service-Account-Token") != "" {
			http.Error(w, "unexpected token", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		text := `{"dashboards":[{"uid":"edge","title":"Edge nginx","type":"dash-db"}],"hasMore":false}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": text}},
			},
		})
	}))
	t.Cleanup(openMCP.Close)

	boards = postJSON(t, srv, "/api/v1/grafana/dashboards", `{"mcp_url":"`+openMCP.URL+`"}`)
	if boards.Code != http.StatusOK || !strings.Contains(boards.Body.String(), "Edge nginx") {
		t.Fatalf("open dashboards status=%d body=%s", boards.Code, boards.Body.String())
	}
	plain := postJSON(t, srv, "/api/v1/applications", `{
		"name":"edge-open","type":"web_server","subtype":"nginx",
		"connector":{"type":"grafana_mcp","mcp_url":"`+openMCP.URL+`","dashboard_uid":"edge","dashboard_title":"Edge nginx"}
	}`)
	if plain.Code != http.StatusCreated || strings.Contains(plain.Body.String(), "token_id") {
		t.Fatalf("open app status=%d body=%s", plain.Code, plain.Body.String())
	}
}

func TestGrafanaPanelSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBox(box); err != nil {
		t.Fatal(err)
	}
	mcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		text := `{"dashboard":{"uid":"edge","panels":[{"id":4,"title":"Nested","type":"logs","targets":[{"expr":"{job=\"edge\"}","datasource":{"uid":"loki","type":"loki"}}]},{"id":5,"title":"Rate","type":"timeseries","datasource":{"type":"prometheus","uid":"prom"},"targets":[{"expr":"up"}]}]}}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": text}},
			},
		})
	}))
	t.Cleanup(mcp.Close)
	srv := New(st, config.Config{})

	missing := postJSON(t, srv, "/api/v1/grafana/panels", `{"mcp_url":"`+mcp.URL+`"}`)
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing dashboard status=%d body=%s", missing.Code, missing.Body.String())
	}
	panels := postJSON(t, srv, "/api/v1/grafana/panels", `{"mcp_url":"`+mcp.URL+`","dashboard_uid":"edge"}`)
	if panels.Code != http.StatusOK || !strings.Contains(panels.Body.String(), `"id":4`) || strings.Contains(panels.Body.String(), "Rate") {
		t.Fatalf("panels status=%d body=%s", panels.Code, panels.Body.String())
	}
	created := postJSON(t, srv, "/api/v1/applications", `{
		"name":"edge-panel","type":"web_server","subtype":"nginx",
		"connector":{"type":"grafana_mcp","mcp_url":"`+mcp.URL+`","dashboard_uid":"edge","dashboard_title":"Edge","panel_id":"4","panel_title":"Nested"}
	}`)
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), `"panel_id":"4"`) {
		t.Fatalf("create status=%d body=%s", created.Code, created.Body.String())
	}
	fromURL := postJSON(t, srv, "/api/v1/applications", `{
		"name":"edge-url","type":"web_server","subtype":"nginx",
		"connector":{"type":"grafana_mcp","mcp_url":"`+mcp.URL+`","panel_url":"https://grafana.example/d/edge/nginx-access?viewPanel=panel-4"}
	}`)
	if fromURL.Code != http.StatusCreated || !strings.Contains(fromURL.Body.String(), `"dashboard_uid":"edge"`) || !strings.Contains(fromURL.Body.String(), `"panel_id":"4"`) || !strings.Contains(fromURL.Body.String(), `"grafana_url":"https://grafana.example"`) {
		t.Fatalf("panel url status=%d body=%s", fromURL.Code, fromURL.Body.String())
	}
}
