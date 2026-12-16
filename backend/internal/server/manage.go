package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) updateConnector(c *gin.Context) {
	var raw json.RawMessage
	if err := c.ShouldBindJSON(&raw); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	conn, err := parseConnectorConfig(raw)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if conn.Type == "" {
		writeError(c, http.StatusBadRequest, errors.New("connector type is required"))
		return
	}
	if conn.Type == "grafana_mcp" {
		if app, err := s.store.GetApplication(c.Param("id")); err == nil && app.ConnectorID != "" {
			if existing, err := s.store.GetConnector(app.ConnectorID); err == nil {
				conn = mergeGrafanaConfig(existing, conn)
			}
		}
	}
	conn, err = s.bindGrafana(conn, raw)
	if err != nil {
		writeGrafanaErr(c, err)
		return
	}
	app, err := s.store.UpsertConnector(c.Param("id"), conn)
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": app})
}

func (s *Server) getSamples(c *gin.Context) {
	item, err := s.store.GetSample(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (s *Server) resetSamples(c *gin.Context) {
	item, err := s.store.ResetSample(c.Param("id"))
	if writeStoreErr(c, err) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}
