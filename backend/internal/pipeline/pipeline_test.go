package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/darkflare/backend/internal/store"
	"github.com/hibiken/asynq"
)

func TestScanDueReleasesLockWhenEnqueueFails(t *testing.T) {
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

	h := &Handler{
		Store: st,
		Enqueue: func(context.Context, store.ClaimedJob) error {
			return fmt.Errorf("redis down")
		},
	}
	if err := h.ScanDue(context.Background(), nil); err == nil {
		t.Fatal("expected enqueue error")
	}
	job, err := st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" {
		t.Fatalf("lock should be released after enqueue fail: %+v", job)
	}

	h.Enqueue = func(context.Context, store.ClaimedJob) error { return nil }
	if err := h.ScanDue(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	job, err = st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID == "" {
		t.Fatal("expected lock after successful enqueue")
	}

	body, err := json.Marshal(SyncPayload{ProcessID: "other", ApplicationID: app.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SyncApp(context.Background(), asynq.NewTask(TaskSyncApp, body)); err != nil {
		t.Fatal(err)
	}
	job, _ = st.GetSyncJob(app.ID)
	if job.LockedByProcessID == "" {
		t.Fatal("mismatch process_id should skip, not unlock")
	}
}

func TestScanDueAnalysisReleasesLockWhenEnqueueFails(t *testing.T) {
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

	h := &Handler{
		Store: st,
		EnqueueAnalyse: func(context.Context, store.ClaimedJob) error {
			return fmt.Errorf("redis down")
		},
	}
	if err := h.ScanDueAnalysis(context.Background(), nil); err == nil {
		t.Fatal("expected enqueue error")
	}
	job, err := st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" {
		t.Fatalf("lock should be released after enqueue fail: %+v", job)
	}

	h.EnqueueAnalyse = func(context.Context, store.ClaimedJob) error { return nil }
	if err := h.ScanDueAnalysis(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	job, err = st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID == "" {
		t.Fatal("expected lock after successful enqueue")
	}

	body, err := json.Marshal(SyncPayload{ProcessID: "other", ApplicationID: app.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.AnalyseApp(context.Background(), asynq.NewTask(TaskAnalyseApp, body)); err != nil {
		t.Fatal(err)
	}
	job, _ = st.GetAnalyseJob(app.ID)
	if job.LockedByProcessID == "" {
		t.Fatal("mismatch process_id should skip, not unlock")
	}
}
