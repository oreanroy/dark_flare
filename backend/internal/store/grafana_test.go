package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkflare/backend/internal/secret"
)

func TestGrafanaTokenEncryptedAndReusable(t *testing.T) {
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

	saved, err := st.CreateGrafanaToken(GrafanaToken{
		Name:       "prod",
		MCPURL:     "http://mcp.example/mcp",
		GrafanaURL: "https://grafana.example",
		Token:      "glsa_secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Token != "" || saved.ID == "" {
		t.Fatalf("%+v", saved)
	}

	var stored string
	if err := st.db.QueryRow(`SELECT token FROM grafana_tokens WHERE id = ?`, saved.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "glsa_secret" || !strings.HasPrefix(stored, "enc:v1:") {
		t.Fatalf("stored=%q", stored)
	}

	listed, err := st.ListGrafanaTokens()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Token != "" || listed[0].Name != "prod" {
		t.Fatalf("%+v", listed)
	}

	got, err := st.GetGrafanaToken(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != "glsa_secret" {
		t.Fatalf("decrypted %q", got.Token)
	}

	conn := Connector{
		Type:      "grafana_mcp",
		LogSource: "dash1",
		Config:    []byte(`{"token_id":"` + saved.ID + `","dashboard_uid":"dash1"}`),
	}
	ready, err := st.MaterializeConnector(conn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ready.Config), "glsa_secret") {
		t.Fatalf("materialized %s", ready.Config)
	}
	if strings.Contains(string(conn.Config), "glsa_secret") {
		t.Fatal("materialize wrote the token back onto the stored config")
	}
}
