package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/darkflare/backend/internal/store"
	tool "github.com/darkflare/harness/tools/extractorgen"
	"github.com/gin-gonic/gin"
)

type extractorBody struct {
	Mapping map[string]string `json:"mapping"`
	Code    string            `json:"extractor_code"`
	Source  string            `json:"source"`
}

func (s *Server) generateExtractor(c *gin.Context) {
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	if app.ActiveParserID == "" || app.ActiveGrammarID == "" {
		writeError(c, http.StatusBadRequest, errors.New("generate a parser before creating an extractor"))
		return
	}
	schema, err := s.store.GetMetadataSchema(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	if len(schema.Fields) == 0 {
		writeError(c, http.StatusBadRequest, errors.New("save a metadata schema before creating an extractor"))
		return
	}
	parser, err := s.store.GetParserArtifact(app.ActiveParserID)
	if writeStoreErr(c, err) {
		return
	}
	grammar, err := s.store.GetGrammar(app.ActiveGrammarID)
	if writeStoreErr(c, err) {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	lines, err := s.metadataSampleLines(ctx, app.ID, identifyMetadataBody{})
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}

	result, err := s.agent.GenerateExtractor(ctx, grammar.Grammar, parser.Parser, schema.Fields, lines)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}

	preview, _ := tool.Project(grammar.Grammar, tool.Extractor{Mapping: result.Mapping}, lines, schema.Fields, 25)
	payload := gin.H{"extractor_run": result, "saved": false, "records": preview.Records, "preview": preview.Report}
	if result.Accepted {
		saved, err := s.store.SaveExtractor(app.ID, store.Extractor{
			ParserID:    parser.ID,
			Code:        result.Code,
			Mapping:     result.Mapping,
			SuccessRate: result.SuccessPercent,
			Source:      result.Source,
		})
		if err != nil {
			writeError(c, http.StatusInternalServerError, err)
			return
		}
		payload["saved"] = true
		payload["extractor"] = saved
		app, _ = s.store.GetApplication(app.ID)
		payload["application"] = app
	}
	c.JSON(http.StatusOK, gin.H{"data": payload})
}

func (s *Server) getExtractor(c *gin.Context) {
	item, err := s.store.GetExtractor(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) saveExtractor(c *gin.Context) {
	var body extractorBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if len(body.Mapping) == 0 {
		writeError(c, http.StatusBadRequest, errors.New("mapping is required"))
		return
	}
	source := body.Source
	if source == "" {
		source = "manual"
	}
	code := body.Code
	if code == "" {
		code = tool.EmitGo(tool.Extractor{Mapping: body.Mapping})
	}
	saved, err := s.store.SaveExtractor(c.Param("id"), store.Extractor{
		Code:    code,
		Mapping: body.Mapping,
		Source:  source,
	})
	if writeStoreErr(c, err) {
		return
	}
	app, _ := s.store.GetApplication(c.Param("id"))
	schema, _ := s.store.GetMetadataSchema(c.Param("id"))
	preview, _ := s.runExtractorPreview(c.Param("id"), saved.Mapping, schema.Fields, 25)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"extractor":   saved,
		"application": app,
		"records":     preview.Records,
		"preview":     preview.Report,
	}})
}

type extractorPreviewBody struct {
	Mapping map[string]string `json:"mapping"`
	Limit   int               `json:"limit"`
}

func (s *Server) previewExtractor(c *gin.Context) {
	var body extractorPreviewBody
	_ = c.ShouldBindJSON(&body)
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	mapping := body.Mapping
	if len(mapping) == 0 {
		stored, err := s.store.GetExtractor(app.ID)
		if writeStoreErr(c, err) {
			return
		}
		mapping = stored.Mapping
	}
	if len(mapping) == 0 {
		writeError(c, http.StatusBadRequest, errors.New("no extractor mapping to apply"))
		return
	}
	schema, err := s.store.GetMetadataSchema(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	limit := body.Limit
	if limit <= 0 {
		limit = 25
	}
	preview, err := s.runExtractorPreview(app.ID, mapping, schema.Fields, limit)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"records": preview.Records,
		"preview": preview.Report,
		"mapping": mapping,
	}})
}

func (s *Server) runExtractorPreview(appID string, mapping map[string]string, fields []string, limit int) (tool.Preview, error) {
	out := tool.Preview{Records: []tool.Record{}}
	if len(mapping) == 0 {
		return out, nil
	}
	app, err := s.store.GetApplication(appID)
	if err != nil {
		return out, err
	}
	if app.ActiveGrammarID == "" {
		return out, errors.New("generate a parser before previewing extracted metadata")
	}
	grammar, err := s.store.GetGrammar(app.ActiveGrammarID)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lines, err := s.metadataSampleLines(ctx, appID, identifyMetadataBody{})
	if err != nil {
		return out, err
	}
	return tool.Project(grammar.Grammar, tool.Extractor{Mapping: mapping}, lines, fields, limit)
}
