package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/ingest"
	"github.com/gin-gonic/gin"
)

type identifyMetadataBody struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Limit int      `json:"limit"`
	Lines []string `json:"lines"`
}

type metadataSchemaBody struct {
	Fields          []string `json:"fields"`
	ApplicationType string   `json:"application_type"`
}

func (s *Server) identifyMetadataFields(c *gin.Context) {
	var body identifyMetadataBody
	_ = c.ShouldBindJSON(&body)

	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()

	lines, err := s.metadataSampleLines(ctx, app.ID, body)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}

	appType := strings.Trim(app.Type+"/"+app.Subtype, "/")
	fields, err := s.agent.GenerateMetadataFields(ctx, appType, lines)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"application_id":   app.ID,
		"application_type": appType,
		"fields":           fields,
	}})
}

func (s *Server) metadataSampleLines(ctx context.Context, appID string, body identifyMetadataBody) ([]string, error) {
	if len(body.Lines) > 0 {
		return body.Lines, nil
	}
	stored, err := s.store.GetSample(appID)
	if err == nil && len(stored.Lines) > 0 {
		return stored.Lines, nil
	}
	conn, err := s.connectorForApp(appID)
	if err != nil {
		if err == errNoConnector {
			return nil, errors.New("no sample logs stored and application has no connector")
		}
		return nil, err
	}
	limit := body.Limit
	if limit <= 0 {
		limit = 100
	}
	sample, err := ingest.Sample(ctx, conn, ingest.SampleRequest{
		From:  parseTime(body.From),
		To:    parseTime(body.To),
		Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	_, _ = s.store.SaveSample(appID, sample.Lines)
	return sample.Lines, nil
}

func (s *Server) getMetadataSchema(c *gin.Context) {
	schema, err := s.store.GetMetadataSchema(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": schema})
}

func (s *Server) saveMetadataSchema(c *gin.Context) {
	var body metadataSchemaBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	var hasField bool
	for _, f := range body.Fields {
		if strings.TrimSpace(f) != "" {
			hasField = true
			break
		}
	}
	if !hasField {
		writeError(c, http.StatusBadRequest, errors.New("at least one metadata field is required"))
		return
	}
	schema, err := s.store.SaveMetadataSchema(c.Param("id"), body.ApplicationType, body.Fields)
	if writeStoreErr(c, err) {
		return
	}
	app, _ := s.store.GetApplication(c.Param("id"))
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"metadata_schema": schema,
		"application":     app,
	}})
}
