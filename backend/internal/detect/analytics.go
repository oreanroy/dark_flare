package detect

import (
	"context"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/darkflare/backend/internal/analytics"
	"time"
)

// Analytics is the ClickHouse surface used by heartbeat scans and investigations.
type Analytics interface {
	EventRange(ctx context.Context, appID string) (time.Time, time.Time, uint64, error)
	Query(ctx context.Context, query string, args ...any) (driver.Rows, error)
	InsertFindings(ctx context.Context, findings []analytics.Finding) error
	WindowSpan(ctx context.Context, appID string, from, to time.Time) (time.Time, time.Time, uint64, error)
	InsertInvestigationFindings(ctx context.Context, findings []analytics.InvestigationFinding) error
	InsertPayloads(ctx context.Context, payloads []analytics.Payload) error
	ListInvestigationFindings(ctx context.Context, appID, investigationID string, limit int) ([]analytics.InvestigationFinding, error)
	ListPayloads(ctx context.Context, appID, investigationID string) ([]analytics.Payload, error)
	DeleteInvestigation(ctx context.Context, appID, investigationID string) error
}

// Investigation names the case a historical scan writes into.
type Investigation struct {
	ID   string
	Name string
}
