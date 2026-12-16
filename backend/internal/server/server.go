package server

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/darkflare/backend/internal/agent"
	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/detect"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

type Server struct {
	store   *store.Store
	agent   *agent.Client
	ch      *analytics.Writer
	detect  *detect.Scanner
	eng     *gin.Engine
	token   string
	origins map[string]struct{}
}

func agentConfig(cfg config.Config) agent.Config {
	out := agent.Config{
		APIKey:     cfg.GroqAPIKey,
		Model:      cfg.GroqModel,
		BaseURL:    cfg.GroqBaseURL,
		PromptsDir: cfg.PromptsDir,
	}
	if cfg.LLMProvider == "" {
		return out
	}
	return agent.Config{
		Provider:   cfg.LLMProvider,
		APIKey:     cfg.LLMAPIKey,
		Model:      cfg.LLMModel,
		BaseURL:    cfg.LLMBaseURL,
		Wire:       cfg.LLMWire,
		KeyEnv:     cfg.LLMKeyEnv,
		PromptsDir: cfg.PromptsDir,
	}
}

func New(st *store.Store, cfg config.Config) *Server {
	s := &Server{
		store:   st,
		agent:   agent.New(agentConfig(cfg)),
		eng:     gin.New(),
		token:   cfg.APIToken,
		origins: cfg.AllowedOrigins(),
	}
	if cfg.ClickHouseDSN != "" {
		w, err := analytics.Open(cfg.ClickHouseDSN)
		if err != nil {
			log.Printf("clickhouse: %v (scan/findings disabled)", err)
		} else {
			s.ch = w
			s.detect = &detect.Scanner{Store: st, CH: w}
		}
	}
	s.eng.Use(gin.Logger(), gin.Recovery(), s.cors(), s.guard())
	s.routes()
	return s
}

func (s *Server) Run(addr string) error {
	return s.eng.Run(addr)
}

func (s *Server) Handler() http.Handler {
	return s.eng
}

func (s *Server) routes() {
	s.eng.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v1 := s.eng.Group("/api/v1")
	{
		v1.GET("/catalog", s.catalog)
		v1.GET("/grafana/tokens", s.listGrafanaTokens)
		v1.POST("/grafana/tokens", s.createGrafanaToken)
		v1.POST("/grafana/dashboards", s.listGrafanaDashboards)
		v1.POST("/grafana/panels", s.listGrafanaPanels)
		v1.GET("/applications", s.listApplications)
		v1.POST("/applications", s.createApplication)
		v1.GET("/applications/:id", s.getApplication)
		v1.PUT("/applications/:id", s.updateApplication)
		v1.DELETE("/applications/:id", s.deleteApplication)
		v1.PUT("/applications/:id/connector", s.updateConnector)
		v1.GET("/applications/:id/samples", s.getSamples)
		v1.POST("/applications/:id/samples", s.sampleLogs)
		v1.DELETE("/applications/:id/samples", s.resetSamples)
		v1.POST("/applications/:id/parser", s.generateParser)
		v1.GET("/applications/:id/metadata", s.getMetadataSchema)
		v1.PUT("/applications/:id/metadata", s.saveMetadataSchema)
		v1.POST("/applications/:id/metadata/identify", s.identifyMetadataFields)
		v1.GET("/applications/:id/extractor", s.getExtractor)
		v1.PUT("/applications/:id/extractor", s.saveExtractor)
		v1.POST("/applications/:id/extractor", s.generateExtractor)
		v1.GET("/applications/:id/extractor/preview", s.previewExtractor)
		v1.POST("/applications/:id/extractor/preview", s.previewExtractor)
		v1.GET("/applications/:id/sync", s.getSync)
		v1.PUT("/applications/:id/sync", s.saveSync)
		v1.GET("/applications/:id/analyse", s.getAnalyse)
		v1.PUT("/applications/:id/analyse", s.saveAnalyse)
		v1.GET("/applications/:id/incidents", s.listIncidents)
		v1.GET("/applications/:id/rules", s.listAppRules)
		v1.POST("/applications/:id/rules", s.saveAppRules)
		v1.PUT("/applications/:id/rules/:ruleId", s.enableAppRule)
		v1.POST("/applications/:id/rules/generate", s.generateAppRules)
		v1.POST("/applications/:id/rules/scan", s.scanAppRules)
		v1.GET("/applications/:id/findings", s.listFindings)
		v1.GET("/applications/:id/investigations", s.listInvestigations)
		v1.POST("/applications/:id/investigations", s.createInvestigation)
		v1.GET("/applications/:id/investigations/:investigationId", s.getInvestigation)
		v1.DELETE("/applications/:id/investigations/:investigationId", s.deleteInvestigation)
		// Older paths kept so existing clients keep working.
		v1.POST("/applications/:id/sample", s.sampleLogs)
		v1.POST("/applications/:id/generate-parser", s.generateParser)

		v1.GET("/parsers", s.listParsers)
		v1.POST("/parsers", s.createParser)
		v1.GET("/parsers/:id", s.getParser)
		v1.PUT("/parsers/:id", s.updateParser)
		v1.DELETE("/parsers/:id", s.deleteParser)

		v1.GET("/rules", s.listRules)
		v1.POST("/rules", s.createRule)
		v1.GET("/rules/:id", s.getRule)
		v1.PUT("/rules/:id", s.updateRule)
		v1.DELETE("/rules/:id", s.deleteRule)

		v1.GET("/workflows", s.listWorkflows)
		v1.POST("/workflows", s.createWorkflow)
		v1.GET("/workflows/:id", s.getWorkflow)
		v1.PUT("/workflows/:id", s.updateWorkflow)
		v1.DELETE("/workflows/:id", s.deleteWorkflow)
	}
}

func (s *Server) cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := strings.TrimRight(c.GetHeader("Origin"), "/")
		if origin != "" && s.originAllowed(origin) {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		}
		if c.Request.Method == http.MethodOptions {
			if origin != "" && !s.originAllowed(origin) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func (s *Server) guard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/health" {
			c.Next()
			return
		}
		origin := strings.TrimRight(c.GetHeader("Origin"), "/")
		if origin != "" && !s.originAllowed(origin) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		if s.token != "" {
			got := bearer(c.GetHeader("Authorization"))
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
		}
		c.Next()
	}
}

func (s *Server) originAllowed(origin string) bool {
	_, ok := s.origins[origin]
	return ok
}

func bearer(header string) string {
	const prefix = "Bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

type applicationBody struct {
	Name      string          `json:"name"`
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	Connector json.RawMessage `json:"connector"`
}

type parserBody struct {
	ApplicationID string          `json:"application_id"`
	Name          string          `json:"name"`
	Version       int             `json:"version"`
	Status        string          `json:"status"`
	Spec          json.RawMessage `json:"spec"`
	Confidence    float64         `json:"confidence"`
}

type ruleBody struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Expression  string `json:"expression"`
	Enabled     *bool  `json:"enabled"`
}

type workflowBody struct {
	ApplicationID string `json:"application_id"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	Schedule      string `json:"schedule"`
}

func (s *Server) listApplications(c *gin.Context) {
	items, err := s.store.ListApplications()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (s *Server) getApplication(c *gin.Context) {
	item, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) createApplication(c *gin.Context) {
	var body applicationBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if body.Name == "" {
		writeError(c, http.StatusBadRequest, errors.New("name is required"))
		return
	}
	conn, err := parseConnectorConfig(body.Connector)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	conn, err = s.bindGrafana(conn, body.Connector)
	if err != nil {
		writeGrafanaErr(c, err)
		return
	}
	item, err := s.store.CreateApplication(store.Application{
		Name:    body.Name,
		Type:    body.Type,
		Subtype: body.Subtype,
	}, conn)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (s *Server) updateApplication(c *gin.Context) {
	var body applicationBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	item, err := s.store.UpdateApplication(c.Param("id"), store.Application{
		Name:    body.Name,
		Type:    body.Type,
		Subtype: body.Subtype,
	})
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) deleteApplication(c *gin.Context) {
	if writeStoreErr(c, s.store.DeleteApplication(c.Param("id"))) {
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) listParsers(c *gin.Context) {
	items, err := s.store.ListParsers()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (s *Server) getParser(c *gin.Context) {
	item, err := s.store.GetParser(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) createParser(c *gin.Context) {
	var body parserBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if body.Name == "" || body.ApplicationID == "" {
		writeError(c, http.StatusBadRequest, errors.New("name and application_id are required"))
		return
	}
	item, err := s.store.CreateParser(store.Parser{
		ApplicationID: body.ApplicationID,
		Name:          body.Name,
		Version:       body.Version,
		Status:        body.Status,
		Spec:          body.Spec,
		Confidence:    body.Confidence,
	})
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (s *Server) updateParser(c *gin.Context) {
	var body parserBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	item, err := s.store.UpdateParser(c.Param("id"), store.Parser{
		ApplicationID: body.ApplicationID,
		Name:          body.Name,
		Version:       body.Version,
		Status:        body.Status,
		Spec:          body.Spec,
		Confidence:    body.Confidence,
	})
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) deleteParser(c *gin.Context) {
	if writeStoreErr(c, s.store.DeleteParser(c.Param("id"))) {
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) listRules(c *gin.Context) {
	items, err := s.store.ListRules()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (s *Server) getRule(c *gin.Context) {
	item, err := s.store.GetRule(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) createRule(c *gin.Context) {
	var body ruleBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if body.Name == "" {
		writeError(c, http.StatusBadRequest, errors.New("name is required"))
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	item, err := s.store.CreateRule(store.Rule{
		Name:        body.Name,
		Description: body.Description,
		Expression:  body.Expression,
		Enabled:     enabled,
	})
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (s *Server) updateRule(c *gin.Context) {
	var body ruleBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	existing, err := s.store.GetRule(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	patch := store.Rule{
		Name:        body.Name,
		Description: body.Description,
		Expression:  body.Expression,
		Enabled:     existing.Enabled,
	}
	if body.Enabled != nil {
		patch.Enabled = *body.Enabled
	}
	item, err := s.store.UpdateRule(c.Param("id"), patch)
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) deleteRule(c *gin.Context) {
	if writeStoreErr(c, s.store.DeleteRule(c.Param("id"))) {
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) listWorkflows(c *gin.Context) {
	items, err := s.store.ListWorkflows()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items})
}

func (s *Server) getWorkflow(c *gin.Context) {
	item, err := s.store.GetWorkflow(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) createWorkflow(c *gin.Context) {
	var body workflowBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if body.ApplicationID == "" {
		writeError(c, http.StatusBadRequest, errors.New("application_id is required"))
		return
	}
	item, err := s.store.CreateWorkflow(store.Workflow{
		ApplicationID: body.ApplicationID,
		Kind:          body.Kind,
		Status:        body.Status,
		Schedule:      body.Schedule,
	})
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (s *Server) updateWorkflow(c *gin.Context) {
	var body workflowBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	item, err := s.store.UpdateWorkflow(c.Param("id"), store.Workflow{
		ApplicationID: body.ApplicationID,
		Kind:          body.Kind,
		Status:        body.Status,
		Schedule:      body.Schedule,
	})
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) deleteWorkflow(c *gin.Context) {
	if writeStoreErr(c, s.store.DeleteWorkflow(c.Param("id"))) {
		return
	}
	c.Status(http.StatusNoContent)
}

func writeStoreErr(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeError(c, http.StatusNotFound, errors.New("not found"))
		return true
	}
	if err == errNoConnector {
		writeError(c, http.StatusBadRequest, err)
		return true
	}
	writeError(c, http.StatusInternalServerError, err)
	return true
}

func writeError(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"error": err.Error()})
}

func parseConnectorConfig(raw json.RawMessage) (store.Connector, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return store.Connector{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return store.Connector{}, err
	}
	c := store.Connector{
		Type:      stringField(m, "type", "connector_type"),
		LogSource: stringField(m, "log_source"),
		UserName:  stringField(m, "username", "user_name"),
		Password:  stringField(m, "password"),
		APIKey:    stringField(m, "api_key", "apikey"),
	}
	for _, k := range []string{"type", "connector_type", "log_source", "username", "user_name", "password", "api_key", "apikey", "token", "service_account_token"} {
		delete(m, k)
	}
	if len(m) == 0 {
		c.Config = json.RawMessage(`{}`)
		return c, nil
	}
	rest, err := json.Marshal(m)
	if err != nil {
		return store.Connector{}, err
	}
	c.Config = rest
	return c, nil
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		}
	}
	return ""
}
