package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkflare/backend/internal/secret"
)

func TestCreateApplicationWithConnector(t *testing.T) {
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

	got, err := st.CreateApplication(Application{
		Name:    "edge-nginx",
		Type:    "web_server",
		Subtype: "nginx",
	}, Connector{
		Type:      "clickhouse",
		LogSource: "darkflare.logs",
		UserName:  "darkflare",
		Password:  "secret",
		APIKey:    "gsk_test",
		Config:    json.RawMessage(`{"dsn":"clickhouse://clickhouse:9000/darkflare"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.ConnectorID == "" || got.Connector == nil {
		t.Fatalf("%+v", got)
	}
	if got.Connector.Password != "" || got.Connector.APIKey != "" {
		t.Fatalf("secrets leaked: %+v", got.Connector)
	}

	loaded, err := st.GetApplication(got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != "edge-nginx" || loaded.Subtype != "nginx" || loaded.Connector.Type != "clickhouse" {
		t.Fatalf("%+v", loaded)
	}
	secret, err := st.GetConnector(loaded.ConnectorID)
	if err != nil {
		t.Fatal(err)
	}
	if secret.Password != "secret" || secret.APIKey != "gsk_test" || secret.UserName != "darkflare" {
		t.Fatalf("%+v", secret)
	}
	var storedUser, storedPass, storedKey string
	if err := st.db.QueryRow(`SELECT user_name, password, api_key FROM connectors WHERE id = ?`, loaded.ConnectorID).Scan(&storedUser, &storedPass, &storedKey); err != nil {
		t.Fatal(err)
	}
	for _, stored := range []string{storedUser, storedPass, storedKey} {
		if stored == "darkflare" || stored == "secret" || stored == "gsk_test" || !strings.HasPrefix(stored, "enc:v1:") {
			t.Fatalf("credential stored in plaintext: %q", stored)
		}
	}
}
