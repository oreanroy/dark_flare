package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/darkflare/backend/connectors"
)

func TestSyncJobsClaimCompleteRelease(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}

	app, err := st.CreateApplication(Application{Name: "edge", Type: "web_server", Subtype: "nginx"}, Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveExtractor(app.ID, Extractor{
		ParserID: p.ID,
		Mapping:  map[string]string{"ip": "Line"},
		Code:     "package extractor\n",
		Source:   "generator",
	}); err != nil {
		t.Fatal(err)
	}

	job, err := st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Frequency != DefaultSyncFrequency || job.LockedByProcessID != "" {
		t.Fatalf("%+v", job)
	}

	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	claimed, err := st.ClaimDueJobs(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0].ApplicationID != app.ID || claimed[0].ProcessID == "" {
		t.Fatalf("%+v", claimed)
	}
	again, err := st.ClaimDueJobs(now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("locked job claimed again: %+v", again)
	}
	held, err := st.JobHeldBy(app.ID, claimed[0].ProcessID)
	if err != nil || !held {
		t.Fatalf("held=%v err=%v", held, err)
	}

	ck := Checkpoint{Ts: now.Add(-time.Hour), Offset: 12}
	ok, err := st.CompleteSyncJob(app.ID, "not-owner", ck, now)
	if err != nil || ok {
		t.Fatalf("wrong owner complete ok=%v err=%v", ok, err)
	}
	ok, err = st.CompleteSyncJob(app.ID, claimed[0].ProcessID, ck, now)
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	job, err = st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" || job.LastCheckpoint.Offset != 12 || job.LastLogSyncAt == nil {
		t.Fatalf("%+v", job)
	}

	soon, err := st.ClaimDueJobs(now.Add(4 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(soon) != 0 {
		t.Fatalf("claimed before frequency elapsed: %+v", soon)
	}
	later, err := st.ClaimDueJobs(now.Add(5*time.Minute + time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(later) != 1 {
		t.Fatalf("expected due after frequency, got %+v", later)
	}
	if err := st.ReleaseSyncJob(later[0].ProcessID); err != nil {
		t.Fatal(err)
	}
	job, err = st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" {
		t.Fatalf("lock not released: %+v", job)
	}
}

func TestReleaseStaleLocks(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(Application{Name: "edge", Type: "web_server"}, Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveExtractor(app.ID, Extractor{ParserID: p.ID, Mapping: map[string]string{"ip": "Line"}, Code: "x", Source: "generator"}); err != nil {
		t.Fatal(err)
	}
	lockedAt := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	claimed, err := st.ClaimDueJobs(lockedAt)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	n, err := st.ReleaseStaleLocks(2*time.Hour, lockedAt.Add(2*time.Hour+time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("released=%d", n)
	}
	job, err := st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" {
		t.Fatalf("still locked: %+v", job)
	}
}

func TestAfterCheckpoint(t *testing.T) {
	ts := time.Date(2015, 5, 17, 10, 5, 3, 0, time.UTC)
	ck := Checkpoint{Ts: ts, Offset: 10}
	if AfterCheckpoint(connectors.Record{Timestamp: ts, Offset: 10}, ck) {
		t.Fatal("equal offset should skip")
	}
	if !AfterCheckpoint(connectors.Record{Timestamp: ts, Offset: 11}, ck) {
		t.Fatal("later offset same second")
	}
	if AfterCheckpoint(connectors.Record{Timestamp: ts.Add(-time.Second), Offset: 99}, ck) {
		t.Fatal("earlier ts")
	}
	if !AfterCheckpoint(connectors.Record{Timestamp: ts.Add(time.Second), Offset: 1}, ck) {
		t.Fatal("later ts")
	}
	noOff := Checkpoint{Ts: ts}
	if AfterCheckpoint(connectors.Record{Timestamp: ts, Offset: 99}, noOff) {
		t.Fatal("same ts without offset should skip")
	}
	if !AfterCheckpoint(connectors.Record{Timestamp: ts.Add(time.Nanosecond)}, noOff) {
		t.Fatal("later ts without offset")
	}
}

func TestSetSyncOrigin(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApplication(Application{Name: "edge", Type: "web_server"}, Connector{Type: "file", LogSource: "/tmp/x.log"})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveExtractor(app.ID, Extractor{ParserID: p.ID, Mapping: map[string]string{"ip": "Line"}, Code: "x", Source: "generator"}); err != nil {
		t.Fatal(err)
	}
	origin := time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC)
	if err := st.SetSyncOrigin(app.ID, &origin); err != nil {
		t.Fatal(err)
	}
	job, err := st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.SyncFrom == nil || !job.SyncFrom.Equal(origin) {
		t.Fatalf("sync_from=%v", job.SyncFrom)
	}
	if err := st.SetSyncOrigin(app.ID, nil); err != nil {
		t.Fatal(err)
	}
	job, err = st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.SyncFrom != nil {
		t.Fatalf("expected unbounded origin, got %v", job.SyncFrom)
	}
	if err := st.SetSyncFrequency(app.ID, 10*60); err != nil {
		t.Fatal(err)
	}
	job, err = st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Frequency != 10*60 {
		t.Fatalf("frequency=%d", job.Frequency)
	}
	if err := st.SetSyncFrequency(app.ID, 60); err == nil {
		t.Fatal("expected reject below 5 minutes")
	}
	if err := st.SetSyncFrequency(app.ID, MaxSyncFrequency+1); err == nil {
		t.Fatal("expected reject above 1 day")
	}
	_, err = st.db.Exec(`UPDATE sync_jobs SET frequency = 60 WHERE application_id = ?`, app.ID)
	if err == nil {
		t.Fatal("expected sqlite trigger to reject 60s")
	}
	_, err = st.db.Exec(`UPDATE sync_jobs SET frequency = ? WHERE application_id = ?`, MaxSyncFrequency+1, app.ID)
	if err == nil {
		t.Fatal("expected sqlite trigger to reject >1 day")
	}
}
