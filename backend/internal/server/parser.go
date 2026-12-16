package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/ingest"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

type sampleBody struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Limit int    `json:"limit"`
}

func (s *Server) sampleLogs(c *gin.Context) {
	var body sampleBody
	_ = c.ShouldBindJSON(&body)
	conn, err := s.connectorForApp(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	res, err := ingest.Sample(c.Request.Context(), conn, ingest.SampleRequest{
		From:  parseTime(body.From),
		To:    parseTime(body.To),
		Limit: body.Limit,
	})
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	saved, err := s.store.SaveSample(c.Param("id"), res.Lines)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"lines":      saved.Lines,
		"records":    res.Records,
		"from":       res.From,
		"to":         res.To,
		"kind":       res.Kind,
		"line_count": saved.LineCount,
		"updated_at": saved.UpdatedAt,
		"sample":     saved,
	}})
}

func (s *Server) generateParser(c *gin.Context) {
	var body sampleBody
	_ = c.ShouldBindJSON(&body)
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	conn, err := s.connectorForApp(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Minute)
	defer cancel()
	sample, err := ingest.Sample(ctx, conn, ingest.SampleRequest{
		From:  parseTime(body.From),
		To:    parseTime(body.To),
		Limit: 500,
	})
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	appType := strings.Trim(app.Type+"/"+app.Subtype, "/")
	result, err := s.agent.GenerateParser(ctx, appType, sample.Lines)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}
	stored, err := s.store.SaveSample(app.ID, sample.Lines)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	payload := gin.H{"parser_run": result, "saved": false, "sample": stored}
	if result.Accepted {
		g, p, run, err := s.store.SaveParserArtifacts(app.ID, result.Grammar, result.Parser, result.SuccessPercent, result.Sample)
		if err != nil {
			writeError(c, http.StatusInternalServerError, err)
			return
		}
		payload["saved"] = true
		payload["grammar_id"] = g.ID
		payload["parser_id"] = p.ID
		payload["parser_run_id"] = run.ID
		app, _ = s.store.GetApplication(app.ID)
		payload["application"] = app
	}
	c.JSON(http.StatusOK, gin.H{"data": payload})
}

func (s *Server) connectorForApp(appID string) (store.Connector, error) {
	app, err := s.store.GetApplication(appID)
	if err != nil {
		return store.Connector{}, err
	}
	if app.ConnectorID == "" {
		return store.Connector{}, errNoConnector
	}
	conn, err := s.store.GetConnector(app.ConnectorID)
	if err != nil {
		return store.Connector{}, err
	}
	return s.store.MaterializeConnector(conn)
}

type simpleError string

func (e simpleError) Error() string { return string(e) }

const errNoConnector simpleError = "application has no connector"

func parseTime(v string) time.Time {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "now") {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t
	}
	if t, err := time.Parse("2006-01-02T15:04", v); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02 15:04:05", v); err == nil {
		return t.UTC()
	}
	return time.Time{}
}
