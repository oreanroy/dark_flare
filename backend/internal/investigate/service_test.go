package investigate

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/detect"
	"github.com/darkflare/backend/internal/detect/bodyfeat"
	"github.com/darkflare/backend/internal/store"
	"github.com/darkflare/backend/internal/syncer"
)

func TestMissingSlices(t *testing.T) {
	from := time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC)
	to := from.Add(2 * time.Hour)
	if got := Missing(time.Time{}, time.Time{}, 0, from, to); len(got) != 1 || !got[0][0].Equal(from) || !got[0][1].Equal(to) {
		t.Fatalf("empty %+v", got)
	}
	if got := Missing(from, to.Add(-time.Millisecond), 4, from, to); len(got) != 0 {
		t.Fatalf("covered %+v", got)
	}
	got := Missing(from.Add(time.Minute), to.Add(-time.Minute), 4, from, to)
	if len(got) != 2 {
		t.Fatalf("partial %+v", got)
	}
}

func TestAnalyzeBodiesMasksAndSkipsNonAttacks(t *testing.T) {
	inv := store.Investigation{ID: "inv", ApplicationID: "app", Name: "probe"}
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.dBjftJeZ4CVP"
	small := `{"password":"secret","email":"ada@example.com"} union select 1 4111 1111 1111 1111 ` + jwt
	large := "union select " + strings.Repeat("A", bodyfeat.MaxPayloadBytes)
	findings := []analytics.InvestigationFinding{
		{Finding: analytics.Finding{EventID: 7, Kind: anomaly_rules.KindMatch, Severity: "high", Ts: time.Now().UTC(), GroupKey: "1.1.1.1"}},
		{Finding: analytics.Finding{EventID: 11, Kind: anomaly_rules.KindMatch, Severity: "critical", Ts: time.Now().UTC(), GroupKey: "2.2.2.2"}},
		{Finding: analytics.Finding{EventID: 8, Kind: anomaly_rules.KindMatch, Severity: "low", Ts: time.Now().UTC()}},
		{Finding: analytics.Finding{EventID: 0, Kind: anomaly_rules.KindAggregate, Severity: "high"}},
	}
	extracted := []syncer.Extracted{
		{EventID: 7, Meta: map[string]string{"request_body": small, "response_body": "ok"}},
		{EventID: 11, Meta: map[string]string{"request_body": large}},
		{EventID: 8, Meta: map[string]string{"request_body": "password=secret"}},
	}
	extra, payloads, _ := AnalyzeBodies(anomaly_rules.WebApplication(), inv, findings, extracted)
	if len(payloads) != 2 {
		t.Fatalf("payloads=%d", len(payloads))
	}
	var smallSide, largeSide analytics.Payload
	for _, p := range payloads {
		if p.InvestigationName != "probe" {
			t.Fatalf("name %s", p.InvestigationName)
		}
		switch p.EventID {
		case 7:
			smallSide = p
		case 11:
			largeSide = p
		default:
			t.Fatalf("unexpected event %d", p.EventID)
		}
	}
	if smallSide.RequestTruncated || !strings.Contains(smallSide.RequestMasked, "[email]") {
		t.Fatalf("%+v", smallSide)
	}
	for _, leak := range []string{"secret", "ada@example.com", "4111", jwt, "eyJ"} {
		if strings.Contains(smallSide.RequestMasked, leak) || strings.Contains(smallSide.ResponseMasked, leak) {
			t.Fatalf("leak %s in %s", leak, smallSide.RequestMasked)
		}
	}
	if !largeSide.RequestTruncated || len(largeSide.RequestMasked) > bodyfeat.MaxPayloadBytes {
		t.Fatalf("large %+v len=%d", largeSide.RequestTruncated, len(largeSide.RequestMasked))
	}
	found := false
	for _, f := range extra {
		if f.RuleName == "body-sqli" && strings.Contains(f.Evidence, `"deep":true`) && f.InvestigationName == "probe" {
			found = true
		}
	}
	if !found {
		t.Fatalf("deep findings %+v", extra)
	}
}

type fakeSync struct {
	windows int
	extract int
	rows    []syncer.Extracted
}

func (f *fakeSync) RunWindow(context.Context, string, time.Time, time.Time) (syncer.Result, error) {
	f.windows++
	return syncer.Result{Lines: 3, Extracted: 3}, nil
}

func (f *fakeSync) ExtractRecords(context.Context, string, time.Time, time.Time) ([]syncer.Extracted, error) {
	f.extract++
	return f.rows, nil
}

type scriptScan struct {
	ch       *memCH
	findings []analytics.InvestigationFinding
}

func (s *scriptScan) ActiveRules(app store.Application) ([]anomaly_rules.Rule, error) {
	return anomaly_rules.For(app.Type, app.Subtype), nil
}

func (s *scriptScan) RunBetween(_ context.Context, _ string, _, _ time.Time, inv detect.Investigation) (detect.ScanResult, []analytics.InvestigationFinding, error) {
	out := make([]analytics.InvestigationFinding, len(s.findings))
	copy(out, s.findings)
	for i := range out {
		out[i].InvestigationID = inv.ID
		out[i].InvestigationName = inv.Name
		out[i].ApplicationID = inv.ID
	}
	if err := s.ch.InsertInvestigationFindings(context.Background(), out); err != nil {
		return detect.ScanResult{}, nil, err
	}
	return detect.ScanResult{Findings: len(out)}, out, nil
}

type memCH struct {
	n        uint64
	min, max time.Time
	findings []analytics.InvestigationFinding
	payloads []analytics.Payload
}

func (m *memCH) EventRange(context.Context, string) (time.Time, time.Time, uint64, error) {
	return time.Time{}, time.Time{}, 0, nil
}
func (m *memCH) Query(context.Context, string, ...any) (driver.Rows, error) {
	return nil, nil
}
func (m *memCH) InsertFindings(context.Context, []analytics.Finding) error { return nil }
func (m *memCH) WindowSpan(context.Context, string, time.Time, time.Time) (time.Time, time.Time, uint64, error) {
	return m.min, m.max, m.n, nil
}
func (m *memCH) InsertInvestigationFindings(_ context.Context, rows []analytics.InvestigationFinding) error {
	m.findings = append(m.findings, rows...)
	return nil
}
func (m *memCH) InsertPayloads(_ context.Context, rows []analytics.Payload) error {
	m.payloads = append(m.payloads, rows...)
	return nil
}
func (m *memCH) ListInvestigationFindings(_ context.Context, _, id string, _ int) ([]analytics.InvestigationFinding, error) {
	var out []analytics.InvestigationFinding
	for _, f := range m.findings {
		if f.InvestigationID == id {
			out = append(out, f)
		}
	}
	return out, nil
}
func (m *memCH) ListPayloads(_ context.Context, _, id string) ([]analytics.Payload, error) {
	var out []analytics.Payload
	for _, p := range m.payloads {
		if p.InvestigationID == id {
			out = append(out, p)
		}
	}
	return out, nil
}
func (m *memCH) DeleteInvestigation(_ context.Context, _, id string) error {
	var findings []analytics.InvestigationFinding
	for _, f := range m.findings {
		if f.InvestigationID != id {
			findings = append(findings, f)
		}
	}
	m.findings = findings
	var payloads []analytics.Payload
	for _, p := range m.payloads {
		if p.InvestigationID != id {
			payloads = append(payloads, p)
		}
	}
	m.payloads = payloads
	return nil
}

func TestServiceSyncsOnlyUncoveredWindows(t *testing.T) {
	st := testStore(t)
	app := testApp(t, st)
	from := time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC)
	to := from.Add(2 * time.Hour)
	ch := &memCH{}
	syncerFake := &fakeSync{}
	svc := &Service{Store: st, Sync: syncerFake, Scan: &scriptScan{ch: ch}, CH: ch}
	view, err := svc.Run(context.Background(), app.ID, Request{Name: "empty-window", From: from.Format(time.RFC3339), To: to.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if syncerFake.windows != 1 || view.Investigation.Status != store.InvestigationComplete {
		t.Fatalf("windows=%d status=%s", syncerFake.windows, view.Investigation.Status)
	}
	if !strings.Contains(view.Investigation.CoverageNote, "synced") {
		t.Fatal(view.Investigation.CoverageNote)
	}
	ch.n = 4
	ch.min = from
	ch.max = to.Add(-time.Millisecond)
	view, err = svc.Run(context.Background(), app.ID, Request{Name: "covered-window", From: from.Format(time.RFC3339), To: to.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	if syncerFake.windows != 1 {
		t.Fatalf("covered range synced, windows=%d", syncerFake.windows)
	}
	if view.Investigation.CoverageNote != "logs already cover this window" {
		t.Fatal(view.Investigation.CoverageNote)
	}
	job, err := st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !job.LastCheckpoint.Ts.IsZero() {
		t.Fatalf("analyse checkpoint moved: %+v", job.LastCheckpoint)
	}
}

func TestServiceDeleteAndDeepScan(t *testing.T) {
	st := testStore(t)
	app, err := st.CreateApplication(store.Application{Name: "app", Type: "web_application", Subtype: "flask"}, store.Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	running, err := st.CreateInvestigation(store.Investigation{
		ApplicationID: app.ID,
		Name:          "still-going",
		From:          time.Now().Add(-time.Hour).UTC(),
		To:            time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ch := &memCH{}
	svc := &Service{Store: st, Sync: &fakeSync{}, Scan: &scriptScan{ch: ch}, CH: ch}
	if err := svc.Delete(context.Background(), app.ID, running.ID); err != store.ErrInvestigationRunning {
		t.Fatalf("delete running: %v", err)
	}
	if _, err := st.GetInvestigation(app.ID, running.ID); err != nil {
		t.Fatal(err)
	}

	ts := time.Date(2015, 5, 17, 9, 0, 0, 0, time.UTC)
	syncerFake := &fakeSync{rows: []syncer.Extracted{{
		EventID: 7,
		Meta:    map[string]string{"request_body": `union select 1 ada@example.com`},
	}}}
	scan := &scriptScan{ch: ch, findings: []analytics.InvestigationFinding{{
		Finding: analytics.Finding{EventID: 7, Kind: anomaly_rules.KindMatch, Severity: "high", RuleName: "sql-injection", Ts: ts, GroupKey: "1.2.3.4"},
	}}}
	svc.Sync = syncerFake
	svc.Scan = scan
	from := ts.Add(-time.Minute)
	to := ts.Add(time.Minute)
	ch.n = 2
	ch.min = from
	ch.max = to
	view, err := svc.Run(context.Background(), app.ID, Request{
		Name: "sqli-case",
		From: from.Format(time.RFC3339),
		To:   to.Format(time.RFC3339),
		Deep: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if syncerFake.extract != 1 {
		t.Fatalf("extract=%d", syncerFake.extract)
	}
	if len(view.Payloads) != 1 || strings.Contains(view.Payloads[0].RequestMasked, "ada@example.com") {
		t.Fatalf("%+v", view.Payloads)
	}
	deepHit := false
	for _, f := range view.Findings {
		if f.InvestigationName != "sqli-case" {
			t.Fatalf("untagged %+v", f)
		}
		if strings.Contains(f.Evidence, `"deep":true`) && f.RuleName == "body-sqli" {
			deepHit = true
		}
	}
	if !deepHit {
		t.Fatalf("findings %+v", view.Findings)
	}
	kept := view.Investigation.ID
	other, err := st.CreateInvestigation(store.Investigation{
		ApplicationID: app.ID, Name: "keep-me", From: from, To: to,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteInvestigation(other.ID, store.InvestigationDone{}); err != nil {
		t.Fatal(err)
	}
	ch.payloads = append(ch.payloads, analytics.Payload{InvestigationID: other.ID, InvestigationName: "keep-me", EventID: 1})
	if err := svc.Delete(context.Background(), app.ID, kept); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetInvestigation(app.ID, kept); err == nil {
		t.Fatal("deleted case still present")
	}
	incs, err := st.ListInvestigationIncidents(kept)
	if err != nil {
		t.Fatal(err)
	}
	if len(incs) != 0 {
		t.Fatalf("incidents left %+v", incs)
	}
	left, err := ch.ListPayloads(context.Background(), app.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].InvestigationName != "keep-me" {
		t.Fatalf("other case payloads %+v", left)
	}
	gone, _ := ch.ListInvestigationFindings(context.Background(), app.ID, kept, 50)
	if len(gone) != 0 {
		t.Fatalf("findings left %+v", gone)
	}
}

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	return st
}

func testApp(t *testing.T, st *store.Store) store.Application {
	t.Helper()
	app, err := st.CreateApplication(store.Application{Name: "edge", Type: "custom"}, store.Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	return app
}
