package store

import (
	"path/filepath"
	"testing"
)

func TestExtractorRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}

	app, err := st.CreateApplication(Application{Name: "edge", Type: "web_server", Subtype: "nginx"}, Connector{})
	if err != nil {
		t.Fatal(err)
	}
	_, p, _, err := st.SaveParserArtifacts(app.ID, "Line ::= [a-z]+", "package p", 99, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}

	empty, err := st.GetExtractor(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if empty.ID != "" || len(empty.Mapping) != 0 {
		t.Fatalf("empty=%+v", empty)
	}

	saved, err := st.SaveExtractor(app.ID, Extractor{
		ParserID:    p.ID,
		Code:        "package extractor\nfunc Extract(map[string]string) map[string]string { return nil }\n",
		Mapping:     map[string]string{"client_ip": "IP", "method": "Method"},
		SuccessRate: 100,
		Source:      "generator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.Mapping["client_ip"] != "IP" || saved.ParserID != p.ID {
		t.Fatalf("%+v", saved)
	}

	loadedApp, err := st.GetApplication(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loadedApp.ExtractorID != saved.ID {
		t.Fatalf("extractor_id=%q", loadedApp.ExtractorID)
	}
	job, err := st.GetSyncJob(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.ApplicationID != app.ID || job.Frequency != DefaultSyncFrequency {
		t.Fatalf("sync_jobs=%+v", job)
	}

	updated, err := st.SaveExtractor(app.ID, Extractor{
		Mapping: map[string]string{"client_ip": "IP", "endpoint": "Path"},
		Code:    "package extractor\n",
		Source:  "manual",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != saved.ID || updated.Mapping["endpoint"] != "Path" || updated.Source != "manual" {
		t.Fatalf("%+v", updated)
	}
}
