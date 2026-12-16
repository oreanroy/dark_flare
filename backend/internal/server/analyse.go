package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

type analyseBody struct {
	Frequency *int `json:"frequency"`
}

func (s *Server) getAnalyse(c *gin.Context) {
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	job, err := s.store.GetAnalyseJob(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": analyseJobJSON(job)})
}

func (s *Server) saveAnalyse(c *gin.Context) {
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	var body analyseBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if body.Frequency == nil {
		writeError(c, http.StatusBadRequest, errors.New("frequency is required"))
		return
	}
	if err := s.store.SetAnalyseFrequency(c.Param("id"), *body.Frequency); err != nil {
		if errors.Is(err, store.ErrAnalyseFrequency) {
			writeError(c, http.StatusBadRequest, err)
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	job, err := s.store.GetAnalyseJob(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": analyseJobJSON(job)})
}

func (s *Server) listIncidents(c *gin.Context) {
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	status := c.DefaultQuery("status", store.IncidentOpen)
	items, err := s.store.ListIncidents(c.Param("id"), status)
	if writeStoreErr(c, err) {
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, inc := range items {
		out = append(out, incidentJSON(inc))
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func analyseJobJSON(job store.AnalyseJob) gin.H {
	var last any
	if job.LastRunTimestamp != nil {
		last = job.LastRunTimestamp.UTC().Format(time.RFC3339)
	}
	ck := job.LastCheckpoint.Marshal()
	var checkpoint any
	if ck != "" {
		checkpoint = ck
	}
	var lastErr any
	if job.LastError != "" {
		lastErr = job.LastError
	}
	return gin.H{
		"application_id":     job.ApplicationID,
		"frequency":          job.Frequency,
		"last_checkpoint":    checkpoint,
		"last_run_timestamp": last,
		"locked":             job.LockedByProcessID != "",
		"last_error":         lastErr,
	}
}

func incidentJSON(inc store.Incident) gin.H {
	return gin.H{
		"id":             inc.ID,
		"application_id": inc.ApplicationID,
		"rule_id":        inc.RuleID,
		"rule_name":      inc.RuleName,
		"severity":       inc.Severity,
		"kind":           inc.Kind,
		"source":         inc.Source,
		"group_key":      inc.GroupKey,
		"status":         inc.Status,
		"first_seen":     inc.FirstSeen.UTC().Format(time.RFC3339Nano),
		"last_seen":      inc.LastSeen.UTC().Format(time.RFC3339Nano),
		"finding_count":  inc.FindingCount,
		"last_evidence":  inc.LastEvidence,
	}
}
