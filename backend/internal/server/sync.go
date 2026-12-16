package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

type syncBody struct {
	From      *string `json:"from"`
	Frequency *int    `json:"frequency"`
}

func (s *Server) getSync(c *gin.Context) {
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	job, err := s.store.GetSyncJob(c.Param("id"))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{
			"application_id":   c.Param("id"),
			"from":             nil,
			"frequency":        store.DefaultSyncFrequency,
			"last_checkpoint":  nil,
			"last_log_sync_at": nil,
		}})
		return
	}
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": syncJobJSON(job)})
}

func (s *Server) saveSync(c *gin.Context) {
	if _, err := s.store.GetApplication(c.Param("id")); writeStoreErr(c, err) {
		return
	}
	var body syncBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	job, err := s.store.GetSyncJob(c.Param("id"))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	from := job.SyncFrom
	if body.From != nil {
		from, err = parseSyncFrom(*body.From)
		if err != nil {
			writeError(c, http.StatusBadRequest, err)
			return
		}
	}
	freq := job.Frequency
	if freq <= 0 {
		freq = store.DefaultSyncFrequency
	}
	if body.Frequency != nil {
		if err := store.ValidateSyncFrequency(*body.Frequency); err != nil {
			writeError(c, http.StatusBadRequest, err)
			return
		}
		freq = *body.Frequency
	}
	if err := s.store.SaveSyncSettings(c.Param("id"), from, freq); err != nil {
		if errors.Is(err, store.ErrSyncFrequency) {
			writeError(c, http.StatusBadRequest, err)
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	job, err = s.store.GetSyncJob(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": syncJobJSON(job)})
}

func syncJobJSON(job store.SyncJob) gin.H {
	var from any
	if job.SyncFrom != nil && !job.SyncFrom.IsZero() {
		from = job.SyncFrom.UTC().Format(time.RFC3339Nano)
	}
	var last any
	if job.LastLogSyncAt != nil {
		last = job.LastLogSyncAt.UTC().Format(time.RFC3339)
	}
	ck := job.LastCheckpoint.Marshal()
	var checkpoint any
	if ck != "" {
		checkpoint = ck
	}
	return gin.H{
		"application_id":   job.ApplicationID,
		"from":             from,
		"frequency":        job.Frequency,
		"last_checkpoint":  checkpoint,
		"last_log_sync_at": last,
		"locked":           job.LockedByProcessID != "",
	}
}

// parseSyncFrom accepts empty/"all" (unbounded history), "now" (this instant), or an RFC3339 / datetime-local value.
func parseSyncFrom(v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "all") || strings.EqualFold(v, "beginning") {
		return nil, nil
	}
	if strings.EqualFold(v, "now") {
		t := time.Now().UTC()
		return &t, nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, v); err == nil {
			t = t.UTC()
			return &t, nil
		}
	}
	return nil, fmt.Errorf("invalid from time %q", v)
}
