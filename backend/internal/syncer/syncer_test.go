package syncer

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/store"
)

type memSink struct {
	events []analytics.Event
}

func (m *memSink) InsertEvents(_ context.Context, events []analytics.Event) error {
	m.events = append(m.events, events...)
	return nil
}

func TestRunParsesExtractsAndAdvancesCheckpoint(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(store.Application{Name: "edge", Type: "web_server", Subtype: "nginx"}, store.Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveExtractor(app.ID, store.Extractor{
		ParserID: p.ID,
		Mapping:  map[string]string{"word": "Line"},
		Code:     "package extractor\n",
		Source:   "generator",
	}); err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2015, 5, 17, 10, 5, 3, 0, time.UTC)
	t1 := t0.Add(time.Second)
	sink := &memSink{}
	r := &Runner{
		Store: st,
		Sink:  sink,
		Read: func(context.Context, store.Connector, connectors.Window) ([]connectors.Record, error) {
			return []connectors.Record{
				{Timestamp: t0, Line: "abc", Offset: 1},
				{Timestamp: t0, Line: "def", Offset: 2},
				{Timestamp: t1, Line: "!!!", Offset: 3},
			}, nil
		},
	}
	res, err := r.Run(context.Background(), app.ID, store.Checkpoint{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Lines != 3 || res.Parsed != 2 || res.Extracted != 2 || res.Failed != 1 {
		t.Fatalf("%+v", res)
	}
	if len(sink.events) != 2 || sink.events[0].EventID == 0 || sink.events[0].FieldsJSON == "" {
		t.Fatalf("events=%+v", sink.events)
	}
	if res.Checkpoint.Offset != 3 {
		t.Fatalf("checkpoint=%+v", res.Checkpoint)
	}

	sink2 := &memSink{}
	r.Sink = sink2
	r.Read = func(context.Context, store.Connector, connectors.Window) ([]connectors.Record, error) {
		return []connectors.Record{
			{Timestamp: t0, Line: "abc", Offset: 1},
			{Timestamp: t0, Line: "def", Offset: 2},
			{Timestamp: t1, Line: "ghi", Offset: 4},
		}, nil
	}
	res2, err := r.Run(context.Background(), app.ID, res.Checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Lines != 1 || res2.Extracted != 1 || res2.Checkpoint.Offset != 4 {
		t.Fatalf("%+v events=%d", res2, len(sink2.events))
	}
	if res.Checkpoint.Ts != t1 || res.Checkpoint.Offset != 3 {
		t.Fatalf("checkpoint must be (ts, offset), got %+v", res.Checkpoint)
	}

	var gotWindow connectors.Window
	r.Read = func(_ context.Context, _ store.Connector, w connectors.Window) ([]connectors.Record, error) {
		gotWindow = w
		return nil, nil
	}
	if _, err := r.Run(context.Background(), app.ID, store.Checkpoint{Ts: t0, Offset: 2}); err != nil {
		t.Fatal(err)
	}
	if !gotWindow.From.Equal(t0) || gotWindow.AfterOffset != 2 {
		t.Fatalf("window cursor=%+v", gotWindow)
	}
}

func TestRunStartsAtSyncFromNotNow(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(store.Application{Name: "edge", Type: "web_server"}, store.Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveExtractor(app.ID, store.Extractor{ParserID: p.ID, Mapping: map[string]string{"word": "Line"}, Code: "x", Source: "generator"}); err != nil {
		t.Fatal(err)
	}
	origin := time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC)
	if err := st.SetSyncOrigin(app.ID, &origin); err != nil {
		t.Fatal(err)
	}
	var gotFrom time.Time
	r := &Runner{
		Store: st,
		Sink:  &memSink{},
		Read: func(_ context.Context, _ store.Connector, w connectors.Window) ([]connectors.Record, error) {
			gotFrom = w.From
			return nil, nil
		},
	}
	if _, err := r.Run(context.Background(), app.ID, store.Checkpoint{}); err != nil {
		t.Fatal(err)
	}
	if !gotFrom.Equal(origin) {
		t.Fatalf("window.From=%v want %v (must not default to now)", gotFrom, origin)
	}
}

func TestRunWindowDoesNotMoveSyncCheckpoint(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(store.Application{Name: "edge", Type: "web_server"}, store.Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveExtractor(app.ID, store.Extractor{ParserID: p.ID, Mapping: map[string]string{"word": "Line"}, Code: "x", Source: "generator"}); err != nil {
		t.Fatal(err)
	}
	origin := time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC)
	if err := st.SetSyncOrigin(app.ID, &origin); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2015, 5, 17, 11, 0, 0, 0, time.UTC)
	r := &Runner{
		Store: st,
		Sink:  &memSink{},
		Read: func(context.Context, store.Connector, connectors.Window) ([]connectors.Record, error) {
			return []connectors.Record{{Timestamp: t0, Line: "abc", Offset: 1}}, nil
		},
	}
	res, err := r.RunWindow(context.Background(), app.ID, t0.Add(-time.Minute), t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if res.Lines != 1 {
		t.Fatalf("%+v", res)
	}
	job, err := st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !job.LastCheckpoint.Ts.IsZero() || job.LastCheckpoint.Offset != 0 {
		t.Fatalf("sync checkpoint changed: %+v", job.LastCheckpoint)
	}
	if job.SyncFrom == nil || !job.SyncFrom.Equal(origin) {
		t.Fatalf("sync origin changed: %+v", job.SyncFrom)
	}
	extracted, err := r.ExtractRecords(context.Background(), app.ID, t0.Add(-time.Minute), t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(extracted) != 1 || extracted[0].EventID != analytics.EventID(app.ID, t0, "abc") || extracted[0].Meta["word"] != "abc" {
		t.Fatalf("%+v", extracted)
	}
}
