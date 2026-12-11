package store

import (
	"path/filepath"
	"testing"
)

func TestMetadataSchemaRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}

	app, err := st.CreateApplication(Application{
		Name:    "edge",
		Type:    "web_server",
		Subtype: "nginx",
	}, Connector{Type: "file", LogSource: "/tmp/access.log"})
	if err != nil {
		t.Fatal(err)
	}

	empty, err := st.GetMetadataSchema(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Fields) != 0 || empty.ApplicationType != "web_server/nginx" {
		t.Fatalf("empty=%+v", empty)
	}

	saved, err := st.SaveMetadataSchema(app.ID, "", []string{" ip ", "method", "ip", "", "status_code"})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || len(saved.Fields) != 3 || saved.Fields[0] != "ip" || saved.Fields[2] != "status_code" {
		t.Fatalf("saved=%+v", saved)
	}

	loadedApp, err := st.GetApplication(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loadedApp.MetadataSchemaID != saved.ID || len(loadedApp.MetadataFields) != 3 {
		t.Fatalf("loadedApp=%+v", loadedApp)
	}

	listed, err := st.ListApplications()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].MetadataSchemaID != saved.ID || len(listed[0].MetadataFields) != 3 {
		t.Fatalf("listed=%+v", listed)
	}

	updated, err := st.SaveMetadataSchema(app.ID, "web_server/nginx", []string{"ip", "endpoint", "user_agent", "status_code"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != saved.ID || len(updated.Fields) != 4 || updated.Fields[1] != "endpoint" {
		t.Fatalf("updated=%+v", updated)
	}
}
