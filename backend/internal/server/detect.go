package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/detect"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

type extraRuleBody struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Severity    string             `json:"severity"`
	Kind        string             `json:"kind"`
	Framework   string             `json:"framework"`
	FrameworkID string             `json:"framework_id"`
	Spec        anomaly_rules.Spec `json:"spec"`
	Enabled     *bool              `json:"enabled"`
}

type enableRuleBody struct {
	Enabled *bool `json:"enabled"`
}

func (s *Server) listAppRules(c *gin.Context) {
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	extras, err := s.store.ListApplicationRules(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	job, err := s.store.GetAnalyseJob(app.ID)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"builtin":           anomaly_rules.For(app.Type, app.Subtype),
		"extra":             extras,
		"last_rule_scan_at": rfc3339Ptr(job.LastRunTimestamp),
		"last_scanned_ts":   checkpointTS(job.LastCheckpoint),
	}})
}

func (s *Server) saveAppRules(c *gin.Context) {
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	var body []extraRuleBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	allowed := s.llmAllowed(app.ID)
	builtin := map[string]bool{}
	for _, n := range anomaly_rules.Names(app.Type, app.Subtype) {
		builtin[strings.ToLower(n)] = true
	}
	rules, err := extraRulesFromBody(body, allowed, builtin)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if err := s.store.ReplaceApplicationRules(app.ID, rules); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	saved, err := s.store.ListApplicationRules(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": saved})
}

func (s *Server) enableAppRule(c *gin.Context) {
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	var body enableRuleBody
	if err := c.ShouldBindJSON(&body); err != nil || body.Enabled == nil {
		writeError(c, http.StatusBadRequest, errors.New("enabled is required"))
		return
	}
	existing, err := s.store.GetApplicationRule(c.Param("ruleId"))
	if writeStoreErr(c, err) {
		return
	}
	if existing.ApplicationID != app.ID {
		writeError(c, http.StatusNotFound, errors.New("not found"))
		return
	}
	updated, err := s.store.SetApplicationRuleEnabled(existing.ID, *body.Enabled)
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func (s *Server) generateAppRules(c *gin.Context) {
	app, err := s.store.GetApplication(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	schema, err := s.store.GetMetadataSchema(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	sample, err := s.store.GetSample(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	allowed := detect.LLMAllowed(schema.Fields)
	fields := make([]string, 0, len(allowed))
	for f := range allowed {
		fields = append(fields, f)
	}
	appType := strings.Trim(app.Type+"/"+app.Subtype, "/")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	generated, err := s.agent.GenerateRules(ctx, appType, fields, anomaly_rules.Names(app.Type, app.Subtype), sample.Lines)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}
	out := make([]store.ApplicationRule, 0, len(generated))
	for _, r := range generated {
		out = append(out, store.ApplicationRule{
			Name:        r.Name,
			Description: r.Description,
			Severity:    r.Severity,
			Kind:        r.Kind,
			Framework:   r.Framework,
			FrameworkID: r.FrameworkID,
			Spec:        r.Spec,
			Enabled:     true,
		})
	}
	if err := s.store.ReplaceApplicationRules(app.ID, out); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	saved, err := s.store.ListApplicationRules(app.ID)
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": saved, "generated": len(saved)})
}

func (s *Server) scanAppRules(c *gin.Context) {
	if s.detect == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("clickhouse is not configured"))
		return
	}
	appID := c.Param("id")
	if _, err := s.store.GetApplication(appID); writeStoreErr(c, err) {
		return
	}
	claimed, err := s.store.ClaimAnalyseNow(appID, time.Now().UTC())
	if writeStoreErr(c, err) {
		return
	}
	if claimed.ProcessID == "" {
		writeError(c, http.StatusConflict, errors.New("analysis is already running"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	res, err := s.detect.Run(ctx, appID, claimed.Checkpoint)
	if err != nil {
		_ = s.store.FailAnalyseJob(appID, claimed.ProcessID, err.Error())
		writeError(c, http.StatusBadGateway, err)
		return
	}
	if _, err := s.store.CompleteAnalyseJob(appID, claimed.ProcessID, res.Checkpoint, time.Now().UTC()); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (s *Server) listFindings(c *gin.Context) {
	if s.ch == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("clickhouse is not configured"))
		return
	}
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	limit := 100
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err == nil && n > 0 {
			limit = n
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	items, err := s.ch.ListFindings(ctx, c.Param("id"), c.Query("incident_id"), limit)
	if err != nil {
		writeError(c, http.StatusBadGateway, err)
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, f := range items {
		out = append(out, findingJSON(f))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (s *Server) llmAllowed(appID string) map[string]bool {
	schema, err := s.store.GetMetadataSchema(appID)
	if err != nil {
		return detect.LLMAllowed(nil)
	}
	return detect.LLMAllowed(schema.Fields)
}

func extraRulesFromBody(body []extraRuleBody, allowed, builtin map[string]bool) ([]store.ApplicationRule, error) {
	out := make([]store.ApplicationRule, 0, len(body))
	seen := map[string]bool{}
	for _, r := range body {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			return nil, errors.New("rule name is required")
		}
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("duplicate rule name %q", name)
		}
		if builtin[strings.ToLower(name)] {
			return nil, fmt.Errorf("rule %q is already in the base pack", name)
		}
		spec := r.Spec
		if spec.Kind == "" {
			spec.Kind = r.Kind
		}
		if spec.Kind == "" {
			spec.Kind = anomaly_rules.KindMatch
		}
		if err := anomaly_rules.ValidateSpec(spec, allowed); err != nil {
			return nil, fmt.Errorf("rule %q: %w", name, err)
		}
		sev := strings.ToLower(r.Severity)
		switch sev {
		case "low", "medium", "high", "critical":
		default:
			sev = "medium"
		}
		enabled := true
		if r.Enabled != nil {
			enabled = *r.Enabled
		}
		seen[strings.ToLower(name)] = true
		out = append(out, store.ApplicationRule{
			Name:        name,
			Description: r.Description,
			Severity:    sev,
			Kind:        spec.Kind,
			Framework:   r.Framework,
			FrameworkID: r.FrameworkID,
			Spec:        spec,
			Enabled:     enabled,
		})
	}
	return out, nil
}

func findingJSON(f analytics.Finding) gin.H {
	return gin.H{
		"finding_id":     strconv.FormatUint(f.FindingID, 10),
		"ts":             f.Ts.UTC().Format(time.RFC3339Nano),
		"application_id": f.ApplicationID,
		"rule_id":        f.RuleID,
		"rule_name":      f.RuleName,
		"severity":       f.Severity,
		"source":         f.Source,
		"kind":           f.Kind,
		"event_id":       strconv.FormatUint(f.EventID, 10),
		"group_key":      f.GroupKey,
		"incident_id":    f.IncidentID,
		"evidence":       f.Evidence,
	}
}

func rfc3339Ptr(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func checkpointTS(ck store.Checkpoint) any {
	if ck.Ts.IsZero() {
		return nil
	}
	return ck.Ts.UTC().Format(time.RFC3339Nano)
}
