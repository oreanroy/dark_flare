package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/investigate"
	"github.com/darkflare/backend/internal/store"
	"github.com/darkflare/backend/internal/syncer"
	"github.com/gin-gonic/gin"
)

func (s *Server) investigationService() *investigate.Service {
	if s == nil || s.store == nil || s.detect == nil || s.ch == nil {
		return nil
	}
	return &investigate.Service{
		Store: s.store,
		Sync:  &syncer.Runner{Store: s.store, Sink: s.ch},
		Scan:  s.detect,
		CH:    s.ch,
	}
}

func (s *Server) listInvestigations(c *gin.Context) {
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	items, err := s.store.ListInvestigations(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, inv := range items {
		out = append(out, investigationJSON(inv))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (s *Server) getInvestigation(c *gin.Context) {
	svc := s.investigationService()
	if svc == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("clickhouse is not configured"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	view, err := svc.Get(ctx, c.Param("id"), c.Param("investigationId"))
	if writeInvestigationErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": investigationViewJSON(view)})
}

func (s *Server) createInvestigation(c *gin.Context) {
	svc := s.investigationService()
	if svc == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("clickhouse is not configured"))
		return
	}
	var body struct {
		Name string `json:"name"`
		From string `json:"from"`
		To   string `json:"to"`
		Deep bool   `json:"deep"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	view, err := svc.Run(ctx, c.Param("id"), investigate.Request{
		Name: body.Name,
		From: body.From,
		To:   body.To,
		Deep: body.Deep,
	})
	if writeInvestigationErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": investigationViewJSON(view)})
}

func (s *Server) deleteInvestigation(c *gin.Context) {
	svc := s.investigationService()
	if svc == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("clickhouse is not configured"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if writeInvestigationErr(c, svc.Delete(ctx, c.Param("id"), c.Param("investigationId"))) {
		return
	}
	c.Status(http.StatusNoContent)
}

func writeInvestigationErr(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, investigate.ErrInput), errors.Is(err, store.ErrInvestigationInput):
		writeError(c, http.StatusBadRequest, err)
	case errors.Is(err, store.ErrInvestigationName), errors.Is(err, store.ErrInvestigationRunning):
		writeError(c, http.StatusConflict, err)
	case errors.Is(err, sql.ErrNoRows):
		writeError(c, http.StatusNotFound, errors.New("not found"))
	default:
		writeError(c, http.StatusBadGateway, err)
	}
	return true
}

func investigationJSON(inv store.Investigation) gin.H {
	return gin.H{
		"id":             inv.ID,
		"application_id": inv.ApplicationID,
		"name":           inv.Name,
		"from":           inv.From.UTC().Format(time.RFC3339),
		"to":             inv.To.UTC().Format(time.RFC3339),
		"deep":           inv.Deep,
		"status":         inv.Status,
		"synced_lines":   inv.SyncedLines,
		"coverage_note":  inv.CoverageNote,
		"note":           inv.Note,
		"error":          inv.Error,
		"finding_count":  inv.FindingCount,
		"incident_count": inv.IncidentCount,
		"created_at":     inv.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func investigationViewJSON(view investigate.View) gin.H {
	findings := make([]gin.H, 0, len(view.Findings))
	for _, f := range view.Findings {
		findings = append(findings, investigationFindingJSON(f))
	}
	incidents := make([]gin.H, 0, len(view.Incidents))
	for _, inc := range view.Incidents {
		incidents = append(incidents, gin.H{
			"id":               inc.ID,
			"investigation_id": inc.InvestigationID,
			"name":             inc.Name,
			"rule_id":          inc.RuleID,
			"rule_name":        inc.RuleName,
			"severity":         inc.Severity,
			"kind":             inc.Kind,
			"group_key":        inc.GroupKey,
			"first_seen":       inc.FirstSeen.UTC().Format(time.RFC3339Nano),
			"last_seen":        inc.LastSeen.UTC().Format(time.RFC3339Nano),
			"finding_count":    inc.FindingCount,
			"last_evidence":    inc.LastEvidence,
		})
	}
	payloads := make([]gin.H, 0, len(view.Payloads))
	for _, p := range view.Payloads {
		payloads = append(payloads, gin.H{
			"investigation_id":   p.InvestigationID,
			"investigation_name": p.InvestigationName,
			"event_id":           strconv.FormatUint(p.EventID, 10),
			"ts":                 p.Ts.UTC().Format(time.RFC3339Nano),
			"request_masked":     p.RequestMasked,
			"response_masked":    p.ResponseMasked,
			"request_truncated":  p.RequestTruncated,
			"response_truncated": p.ResponseTruncated,
		})
	}
	return gin.H{
		"investigation": investigationJSON(view.Investigation),
		"findings":      findings,
		"incidents":     incidents,
		"payloads":      payloads,
	}
}

func investigationFindingJSON(f analytics.InvestigationFinding) gin.H {
	return gin.H{
		"finding_id":         strconv.FormatUint(f.FindingID, 10),
		"ts":                 f.Ts.UTC().Format(time.RFC3339Nano),
		"application_id":     f.ApplicationID,
		"investigation_id":   f.InvestigationID,
		"investigation_name": f.InvestigationName,
		"rule_id":            f.RuleID,
		"rule_name":          f.RuleName,
		"severity":           f.Severity,
		"source":             f.Source,
		"kind":               f.Kind,
		"event_id":           strconv.FormatUint(f.EventID, 10),
		"group_key":          f.GroupKey,
		"incident_id":        f.IncidentID,
		"evidence":           f.Evidence,
	}
}
