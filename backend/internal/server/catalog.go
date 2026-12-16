package server

import "github.com/gin-gonic/gin"

func (s *Server) catalog(c *gin.Context) {
	c.JSON(200, gin.H{
		"application_types": []map[string]any{
			{"id": "web_server", "label": "Web server", "subtypes": []string{"nginx", "apache"}},
			{"id": "web_application", "label": "Web application", "subtypes": []string{"flask", "django", "spring"}},
			{"id": "database", "label": "Database", "subtypes": []string{"postgres", "sqlite", "redis", "rds"}},
			{"id": "api_gateway", "label": "API gateway", "subtypes": []string{"kong", "tyk"}},
		},
		"connectors": []map[string]any{
			{"id": "file", "label": "Log file", "fields": []field{{"path", "File path", false}, {"glob", "Glob", false}}},
			{"id": "kafka", "label": "Kafka", "fields": []field{{"brokers", "Brokers (comma-separated)", false}, {"topic", "Topic", false}}},
			{"id": "clickhouse", "label": "ClickHouse", "fields": []field{{"dsn", "DSN", false}, {"table", "Table", false}}},
			{"id": "postgres", "label": "Postgres", "fields": []field{{"dsn", "DSN", false}, {"table", "Table", false}}},
			{"id": "sqlite", "label": "SQLite", "fields": []field{{"dsn", "DSN / file", false}, {"table", "Table", false}}},
			{"id": "mcp", "label": "MCP", "fields": []field{{"url", "MCP URL", false}, {"tool", "Tool", false}, {"backend", "Backend", false}}},
			{"id": "grafana_mcp", "label": "Grafana MCP", "fields": []field{}},
		},
	})
}

type field struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`
}
