package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/darkflare/backend/connectors/grafana"
	"github.com/darkflare/backend/internal/secret"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

type inputError string

func (e inputError) Error() string { return string(e) }

type grafanaTokenBody struct {
	Name       string `json:"name"`
	GrafanaURL string `json:"grafana_url"`
	MCPURL     string `json:"mcp_url"`
	Token      string `json:"token"`
}

type grafanaDashboardBody struct {
	TokenID    string `json:"token_id"`
	MCPURL     string `json:"mcp_url"`
	GrafanaURL string `json:"grafana_url"`
	Token      string `json:"token"`
	Query      string `json:"query"`
}

func (s *Server) listGrafanaTokens(c *gin.Context) {
	items, err := s.store.ListGrafanaTokens()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (s *Server) createGrafanaToken(c *gin.Context) {
	var body grafanaTokenBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	saved, err := s.store.CreateGrafanaToken(store.GrafanaToken{
		Name:       body.Name,
		GrafanaURL: body.GrafanaURL,
		MCPURL:     body.MCPURL,
		Token:      body.Token,
	})
	if err != nil {
		writeGrafanaErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": saved})
}

func (s *Server) listGrafanaDashboards(c *gin.Context) {
	var body grafanaDashboardBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	cfg, err := s.grafanaSearchConfig(body)
	if err != nil {
		writeGrafanaErr(c, err)
		return
	}
	items, err := grafana.SearchDashboards(c.Request.Context(), cfg, body.Query)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (s *Server) bindGrafana(conn store.Connector, raw json.RawMessage) (store.Connector, error) {
	if conn.Type != "grafana_mcp" {
		return conn, nil
	}
	var body map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			return store.Connector{}, err
		}
	}
	cfg := map[string]any{}
	if len(conn.Config) > 0 {
		if err := json.Unmarshal(conn.Config, &cfg); err != nil {
			return store.Connector{}, err
		}
	}
	token := strings.TrimSpace(stringField(body, "token", "service_account_token"))
	if token != "" {
		name := strings.TrimSpace(stringField(body, "token_name"))
		if name == "" {
			name = "grafana"
		}
		saved, err := s.store.CreateGrafanaToken(store.GrafanaToken{
			Name:       name,
			MCPURL:     firstString(stringField(cfg, "mcp_url"), stringField(body, "mcp_url")),
			GrafanaURL: firstString(stringField(cfg, "grafana_url"), stringField(body, "grafana_url")),
			Token:      token,
		})
		if err != nil {
			return store.Connector{}, err
		}
		cfg["token_id"] = saved.ID
		if strings.TrimSpace(strOf(cfg["mcp_url"])) == "" {
			cfg["mcp_url"] = saved.MCPURL
		}
		if strings.TrimSpace(strOf(cfg["grafana_url"])) == "" {
			cfg["grafana_url"] = saved.GrafanaURL
		}
	}
	delete(cfg, "token")
	delete(cfg, "token_name")
	delete(cfg, "service_account_token")
	tokenID := strings.TrimSpace(strOf(cfg["token_id"]))
	mcpURL := strings.TrimSpace(firstString(strOf(cfg["mcp_url"]), stringField(body, "mcp_url")))
	if tokenID != "" {
		tok, err := s.store.GetGrafanaToken(tokenID)
		if err != nil {
			return store.Connector{}, err
		}
		if mcpURL == "" {
			mcpURL = tok.MCPURL
		}
		if strings.TrimSpace(strOf(cfg["grafana_url"])) == "" {
			cfg["grafana_url"] = tok.GrafanaURL
		}
	}
	if mcpURL == "" {
		return store.Connector{}, inputError("mcp url is required")
	}
	cfg["mcp_url"] = mcpURL
	uid := strings.TrimSpace(firstString(strOf(cfg["dashboard_uid"]), conn.LogSource))
	if uid == "" {
		return store.Connector{}, inputError("grafana dashboard is required")
	}
	cfg["dashboard_uid"] = uid
	conn.LogSource = uid
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return store.Connector{}, err
	}
	conn.Config = encoded
	return conn, nil
}

func mergeGrafanaConfig(existing, incoming store.Connector) store.Connector {
	if existing.Type != "grafana_mcp" || incoming.Type != "grafana_mcp" {
		return incoming
	}
	oldCfg := map[string]any{}
	newCfg := map[string]any{}
	_ = json.Unmarshal(existing.Config, &oldCfg)
	_ = json.Unmarshal(incoming.Config, &newCfg)
	for _, key := range []string{"token_id", "dashboard_uid", "dashboard_title", "mcp_url", "grafana_url"} {
		if strings.TrimSpace(strOf(newCfg[key])) == "" && strings.TrimSpace(strOf(oldCfg[key])) != "" {
			newCfg[key] = oldCfg[key]
		}
	}
	if strings.TrimSpace(incoming.LogSource) == "" {
		incoming.LogSource = existing.LogSource
	}
	if raw, err := json.Marshal(newCfg); err == nil {
		incoming.Config = raw
	}
	return incoming
}

func (s *Server) grafanaSearchConfig(body grafanaDashboardBody) (grafana.Config, error) {
	tokenID := strings.TrimSpace(body.TokenID)
	mcpURL := strings.TrimSpace(body.MCPURL)
	typedToken := strings.TrimSpace(body.Token)
	if tokenID != "" && typedToken == "" {
		tok, err := s.store.GetGrafanaToken(tokenID)
		if err != nil {
			return grafana.Config{}, err
		}
		if mcpURL == "" {
			mcpURL = tok.MCPURL
		}
		return grafana.Config{
			MCPURL:     mcpURL,
			GrafanaURL: firstString(body.GrafanaURL, tok.GrafanaURL),
			Token:      tok.Token,
		}, nil
	}
	if mcpURL == "" {
		return grafana.Config{}, inputError("mcp url is required")
	}
	return grafana.Config{
		MCPURL:     mcpURL,
		GrafanaURL: strings.TrimSpace(body.GrafanaURL),
		Token:      typedToken,
	}, nil
}

func writeGrafanaErr(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	var input inputError
	if errors.As(err, &input) || errors.Is(err, store.ErrGrafanaInput) || errors.Is(err, store.ErrGrafanaToken) {
		status = http.StatusBadRequest
	}
	if errors.Is(err, secret.ErrNotConfigured) {
		status = http.StatusInternalServerError
	}
	writeError(c, status, err)
}

func firstString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}
