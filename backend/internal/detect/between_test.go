package detect

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/store"
)

type fakeRows struct {
	rows [][]any
	i    int
	err  error
}

func (f *fakeRows) Next() bool {
	if f.i >= len(f.rows) {
		return false
	}
	f.i++
	return true
}

func (f *fakeRows) Scan(dest ...any) error {
	row := f.rows[f.i-1]
	for i, d := range dest {
		switch p := d.(type) {
		case *string:
			*p = row[i].(string)
		case *uint64:
			*p = row[i].(uint64)
		case *time.Time:
			*p = row[i].(time.Time)
		default:
			return fmt.Errorf("unsupported scan %T", d)
		}
	}
	return nil
}

func (f *fakeRows) ScanStruct(any) error             { return fmt.Errorf("not implemented") }
func (f *fakeRows) ColumnTypes() []driver.ColumnType { return nil }
func (f *fakeRows) Totals(...any) error              { return nil }
func (f *fakeRows) Columns() []string                { return nil }
func (f *fakeRows) Close() error                     { return nil }
func (f *fakeRows) Err() error                       { return f.err }
func (f *fakeRows) HasData() bool                    { return f.i < len(f.rows) || len(f.rows) > 0 }

type memCH struct {
	heartbeat int
	findings  []analytics.InvestigationFinding
	ts        time.Time
}

func (m *memCH) EventRange(context.Context, string) (time.Time, time.Time, uint64, error) {
	return time.Time{}, time.Time{}, 0, nil
}
func (m *memCH) Query(context.Context, string, ...any) (driver.Rows, error) {
	return &fakeRows{rows: [][]any{{uint64(7), m.ts, `{"client_ip":"9.9.9.9"}`}}}, nil
}
func (m *memCH) InsertFindings(context.Context, []analytics.Finding) error {
	m.heartbeat++
	return nil
}
func (m *memCH) WindowSpan(context.Context, string, time.Time, time.Time) (time.Time, time.Time, uint64, error) {
	return time.Time{}, time.Time{}, 0, nil
}
func (m *memCH) InsertInvestigationFindings(_ context.Context, rows []analytics.InvestigationFinding) error {
	m.findings = append(m.findings, rows...)
	return nil
}
func (m *memCH) InsertPayloads(context.Context, []analytics.Payload) error { return nil }
func (m *memCH) ListInvestigationFindings(context.Context, string, string, int) ([]analytics.InvestigationFinding, error) {
	return m.findings, nil
}
func (m *memCH) ListPayloads(context.Context, string, string) ([]analytics.Payload, error) {
	return nil, nil
}
func (m *memCH) DeleteInvestigation(context.Context, string, string) error { return nil }

func TestRunBetweenIsolatesHeartbeat(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(store.Application{Name: "edge", Type: "custom"}, store.Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceApplicationRules(app.ID, []store.ApplicationRule{{
		Name:     "body-hit",
		Severity: "high",
		Kind:     anomaly_rules.KindMatch,
		Spec:     anomaly_rules.Spec{Kind: anomaly_rules.KindMatch, Where: []anomaly_rules.Predicate{anomaly_rules.P("body_sql_kw", "gte", 1)}},
		Enabled:  true,
	}}); err != nil {
		t.Fatal(err)
	}
	claimed, err := st.ClaimAnalyseNow(app.ID, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	ck := store.Checkpoint{Ts: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC), Offset: 9}
	if _, err := st.CompleteAnalyseJob(app.ID, claimed.ProcessID, ck, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	to := time.Now().UTC()
	if _, err := st.CreateInvestigation(store.Investigation{
		ApplicationID: app.ID,
		Name:          "case-alpha",
		From:          to.Add(-time.Hour),
		To:            to,
	}); err != nil {
		t.Fatal(err)
	}
	created, err := st.ListInvestigations(app.ID)
	if err != nil || len(created) != 1 {
		t.Fatal(err)
	}
	if _, err := st.AttachIncident(store.IncidentHit{
		ApplicationID: app.ID,
		RuleID:        "live-rule",
		RuleName:      "live",
		Severity:      "high",
		Kind:          anomaly_rules.KindMatch,
		Ts:            to.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	ch := &memCH{ts: to.Add(-time.Minute)}
	s := &Scanner{Store: st, CH: ch}
	_, got, err := s.RunBetween(context.Background(), app.ID, to.Add(-time.Hour), to, Investigation{ID: created[0].ID, Name: "case-alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if ch.heartbeat != 0 {
		t.Fatal("heartbeat findings were written")
	}
	if len(got) != 1 || got[0].InvestigationName != "case-alpha" {
		t.Fatalf("%+v", got)
	}
	job, err := st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !job.LastCheckpoint.Ts.Equal(ck.Ts) || job.LastCheckpoint.Offset != ck.Offset {
		t.Fatalf("checkpoint changed: %+v", job.LastCheckpoint)
	}
	open, err := st.ListIncidents(app.ID, store.IncidentOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Status != store.IncidentOpen {
		t.Fatalf("live incidents %+v", open)
	}
	incs, err := st.ListInvestigationIncidents(created[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(incs) != 1 || incs[0].Name != "case-alpha" {
		t.Fatalf("%+v", incs)
	}
}
