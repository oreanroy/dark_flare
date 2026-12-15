package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAnalyseJobsClaimCompleteRelease(t *testing.T) {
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
	job, err := st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Frequency != DefaultAnalyseFrequency || job.LockedByProcessID != "" {
		t.Fatalf("%+v", job)
	}

	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	claimed, err := st.ClaimDueAnalyseJobs(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0].ApplicationID != app.ID || claimed[0].ProcessID == "" {
		t.Fatalf("%+v", claimed)
	}
	again, err := st.ClaimDueAnalyseJobs(now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("locked job claimed again: %+v", again)
	}
	held, err := st.AnalyseJobHeldBy(app.ID, claimed[0].ProcessID)
	if err != nil || !held {
		t.Fatalf("held=%v err=%v", held, err)
	}

	ck := Checkpoint{Ts: now.Add(-time.Hour)}
	ok, err := st.CompleteAnalyseJob(app.ID, "not-owner", ck, now)
	if err != nil || ok {
		t.Fatalf("wrong owner complete ok=%v err=%v", ok, err)
	}
	ok, err = st.CompleteAnalyseJob(app.ID, claimed[0].ProcessID, ck, now)
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	job, err = st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" || job.LastCheckpoint.Ts.IsZero() || job.LastRunTimestamp == nil {
		t.Fatalf("%+v", job)
	}

	soon, err := st.ClaimDueAnalyseJobs(now.Add(4 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(soon) != 0 {
		t.Fatalf("claimed before frequency elapsed: %+v", soon)
	}
	later, err := st.ClaimDueAnalyseJobs(now.Add(5*time.Minute + time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(later) != 1 {
		t.Fatalf("expected due after frequency, got %+v", later)
	}
	if err := st.ReleaseAnalyseJob(later[0].ProcessID); err != nil {
		t.Fatal(err)
	}
	job, err = st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" {
		t.Fatalf("lock not released: %+v", job)
	}
}

func TestAnalyseLockIndependentOfSync(t *testing.T) {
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
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	syncClaimed, err := st.ClaimDueJobs(now)
	if err != nil || len(syncClaimed) != 1 {
		t.Fatalf("sync claim=%+v err=%v", syncClaimed, err)
	}
	analyseClaimed, err := st.ClaimDueAnalyseJobs(now)
	if err != nil || len(analyseClaimed) != 1 {
		t.Fatalf("analyse claim=%+v err=%v", analyseClaimed, err)
	}
	if analyseClaimed[0].ProcessID == syncClaimed[0].ProcessID {
		t.Fatal("expected distinct process ids")
	}
}

func TestAnalyseFrequencyBounds(t *testing.T) {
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
	if err := st.SetAnalyseFrequency(app.ID, 10*60); err != nil {
		t.Fatal(err)
	}
	job, err := st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Frequency != 10*60 {
		t.Fatalf("frequency=%d", job.Frequency)
	}
	if err := st.SetAnalyseFrequency(app.ID, 60); err == nil {
		t.Fatal("expected reject below 5 minutes")
	}
	if err := st.SetAnalyseFrequency(app.ID, MaxAnalyseFrequency+1); err == nil {
		t.Fatal("expected reject above 1 day")
	}
	_, err = st.db.Exec(`UPDATE analyse_jobs SET frequency = 60 WHERE application_id = ?`, app.ID)
	if err == nil {
		t.Fatal("expected sqlite trigger to reject 60s")
	}
	_, err = st.db.Exec(`UPDATE analyse_jobs SET frequency = ? WHERE application_id = ?`, MaxAnalyseFrequency+1, app.ID)
	if err == nil {
		t.Fatal("expected sqlite trigger to reject >1 day")
	}
}

func TestReleaseStaleAnalyseLocks(t *testing.T) {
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
	lockedAt := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	claimed, err := st.ClaimDueAnalyseJobs(lockedAt)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim=%+v err=%v", claimed, err)
	}
	n, err := st.ReleaseStaleAnalyseLocks(2*time.Hour, lockedAt.Add(2*time.Hour+time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("released=%d", n)
	}
	job, err := st.GetAnalyseJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.LockedByProcessID != "" {
		t.Fatalf("still locked: %+v", job)
	}
}

func TestClaimAnalyseNowIgnoresFrequency(t *testing.T) {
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
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	first, err := st.ClaimDueAnalyseJobs(now)
	if err != nil || len(first) != 1 {
		t.Fatalf("%+v %v", first, err)
	}
	ok, err := st.CompleteAnalyseJob(app.ID, first[0].ProcessID, Checkpoint{Ts: now}, now)
	if err != nil || !ok {
		t.Fatal(err)
	}
	manual, err := st.ClaimAnalyseNow(app.ID, now.Add(time.Minute))
	if err != nil || manual.ProcessID == "" {
		t.Fatalf("manual=%+v err=%v", manual, err)
	}
	busy, err := st.ClaimAnalyseNow(app.ID, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if busy.ProcessID != "" {
		t.Fatalf("expected empty claim while locked: %+v", busy)
	}
}
