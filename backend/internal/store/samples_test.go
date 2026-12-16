package store

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/darkflare/backend/internal/secret"
)

func TestSampleRoundTripAndConnectorUpdate(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBox(box); err != nil {
		t.Fatal(err)
	}

	app, err := st.CreateApplication(Application{
		Name: "edge", Type: "web_server", Subtype: "nginx",
	}, Connector{
		Type: "kafka", LogSource: "logs", UserName: "user", Password: "secret", APIKey: "key",
		Config: json.RawMessage(`{"topic":"logs"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	saved, err := st.SaveSample(app.ID, []string{"one", "two"})
	if err != nil {
		t.Fatal(err)
	}
	if saved.LineCount != 2 || saved.Lines[0] != "one" {
		t.Fatalf("%+v", saved)
	}
	got, err := st.GetSample(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LineCount != 2 {
		t.Fatalf("%+v", got)
	}

	listed, err := st.ListApplications()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].SampleCount != 2 || listed[0].LogSource != "logs" || listed[0].ConnectorType != "kafka" {
		t.Fatalf("%+v", listed[0])
	}
	if listed[0].Connector == nil || listed[0].Connector.Password != "" || !listed[0].Connector.HasPassword {
		t.Fatalf("list connector: %+v", listed[0].Connector)
	}

	updated, err := st.UpsertConnector(app.ID, Connector{
		Type: "file", LogSource: "/var/log/nginx/access.log", UserName: "user",
		Config: json.RawMessage(`{"path":"/var/log/nginx/access.log"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Connector == nil || updated.Connector.Type != "file" || updated.Connector.Password != "" || !updated.Connector.HasPassword {
		t.Fatalf("%+v", updated.Connector)
	}
	secret, err := st.GetConnector(updated.ConnectorID)
	if err != nil {
		t.Fatal(err)
	}
	if secret.Password != "secret" || secret.APIKey != "key" || secret.LogSource != "/var/log/nginx/access.log" {
		t.Fatalf("secrets or source changed: %+v", secret)
	}

	replaced, err := st.UpsertConnector(app.ID, Connector{
		Type: "file", LogSource: "/var/log/nginx/access.log", Password: "new", APIKey: "new-key",
		Config: json.RawMessage(`{"path":"/var/log/nginx/access.log"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	secret, err = st.GetConnector(replaced.ConnectorID)
	if err != nil {
		t.Fatal(err)
	}
	if secret.Password != "new" || secret.APIKey != "new-key" {
		t.Fatalf("secret not replaced: %+v", secret)
	}

	cleared, err := st.ResetSample(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.LineCount != 0 || len(cleared.Lines) != 0 {
		t.Fatalf("%+v", cleared)
	}
	again, err := st.GetSample(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.LineCount != 0 {
		t.Fatalf("%+v", again)
	}
}
