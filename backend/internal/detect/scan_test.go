package detect

import (
	"path/filepath"
	"testing"

	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/store"
)

func TestActiveRulesMergesPackAndExtras(t *testing.T) {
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
	if err := st.ReplaceApplicationRules(app.ID, []store.ApplicationRule{{
		Name:     "custom-secret",
		Severity: "high",
		Kind:     anomaly_rules.KindMatch,
		Spec:     anomaly_rules.Spec{Kind: anomaly_rules.KindMatch, Where: []anomaly_rules.Predicate{anomaly_rules.P("endpoint", "contains", "/secret")}},
		Enabled:  true,
	}, {
		Name:     "disabled-one",
		Severity: "low",
		Kind:     anomaly_rules.KindMatch,
		Spec:     anomaly_rules.Spec{Kind: anomaly_rules.KindMatch, Where: []anomaly_rules.Predicate{anomaly_rules.P("endpoint", "contains", "/x")}},
		Enabled:  false,
	}}); err != nil {
		t.Fatal(err)
	}
	s := &Scanner{Store: st}
	got, err := s.ActiveRules(app)
	if err != nil {
		t.Fatal(err)
	}
	pack := anomaly_rules.For("web_server", "nginx")
	names := map[string]string{}
	for _, r := range got {
		names[r.Name] = r.Source
	}
	if len(got) != len(pack)+1 {
		t.Fatalf("got %d want %d+1", len(got), len(pack))
	}
	if names["custom-secret"] != anomaly_rules.SourceLLM {
		t.Fatalf("%+v", names)
	}
	if _, ok := names["disabled-one"]; ok {
		t.Fatal("disabled extra should be omitted")
	}
	if names["path-traversal"] != anomaly_rules.SourceBuiltin {
		t.Fatal("missing builtin")
	}
}
