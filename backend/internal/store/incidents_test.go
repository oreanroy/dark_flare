package store

import (
	"path/filepath"
	"testing"
	"time"
)

func readyApp(t *testing.T, st *Store) Application {
	t.Helper()
	app, err := st.CreateApplication(Application{Name: "edge", Type: "web_server"}, Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestAttachIncidentStitchesSameCampaign(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app := readyApp(t, st)
	t0 := time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC)
	hit := IncidentHit{
		ApplicationID: app.ID,
		RuleID:        "auth-failure-burst",
		RuleName:      "auth-failure-burst",
		Severity:      "medium",
		Kind:          "aggregate",
		Source:        "builtin",
		GroupKey:      "1.2.3.4",
		Evidence:      `{"count":20}`,
		Ts:            t0,
	}
	id, err := st.AttachIncident(hit)
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for i := 1; i < 12; i++ {
		hit.Ts = t0.Add(time.Duration(i) * 5 * time.Minute)
		got, err := st.AttachIncident(hit)
		if err != nil {
			t.Fatal(err)
		}
		if got != id {
			t.Fatalf("tick %d opened a new incident %s want %s", i, got, id)
		}
		last = got
	}
	list, err := st.ListIncidents(app.ID, IncidentOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != last || list[0].FindingCount != 12 {
		t.Fatalf("%+v", list)
	}
	if !list[0].FirstSeen.Equal(t0) {
		t.Fatalf("first_seen=%v", list[0].FirstSeen)
	}
	wantLast := t0.Add(11 * 5 * time.Minute)
	if !list[0].LastSeen.Equal(wantLast) {
		t.Fatalf("last_seen=%v want %v", list[0].LastSeen, wantLast)
	}
}

func TestAttachIncidentSplitsAfterQuiet(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app := readyApp(t, st)
	t0 := time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC)
	hit := IncidentHit{ApplicationID: app.ID, RuleID: "r", RuleName: "r", GroupKey: "1.2.3.4", Ts: t0}
	id1, err := st.AttachIncident(hit)
	if err != nil {
		t.Fatal(err)
	}
	hit.Ts = t0.Add(30 * time.Minute)
	id2, err := st.AttachIncident(hit)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("30m gap should stitch %s vs %s", id1, id2)
	}
	hit.Ts = t0.Add(2 * time.Hour)
	id3, err := st.AttachIncident(hit)
	if err != nil {
		t.Fatal(err)
	}
	if id3 == id1 {
		t.Fatal("2h gap should open a new incident")
	}
	open, err := st.ListIncidents(app.ID, IncidentOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].ID != id3 {
		t.Fatalf("open=%+v", open)
	}
	closed, err := st.ListIncidents(app.ID, IncidentClosed)
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0].ID != id1 {
		t.Fatalf("closed=%+v", closed)
	}
}

func TestCloseQuietIncidents(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app := readyApp(t, st)
	t0 := time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC)
	if _, err := st.AttachIncident(IncidentHit{ApplicationID: app.ID, RuleID: "r", RuleName: "r", GroupKey: "ip", Ts: t0}); err != nil {
		t.Fatal(err)
	}
	n, err := st.CloseQuietIncidents(app.ID, t0.Add(61*time.Minute), IncidentQuiet)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("closed=%d", n)
	}
	open, err := st.ListIncidents(app.ID, IncidentOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("%+v", open)
	}
}
