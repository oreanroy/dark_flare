package store

import (
	"path/filepath"
	"testing"

	"github.com/darkflare/backend/internal/anomaly_rules"
)

func TestReplaceApplicationRules(t *testing.T) {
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
	err = st.ReplaceApplicationRules(app.ID, []ApplicationRule{{
		Name:        "custom-login-spike",
		Description: "extra",
		Severity:    "high",
		Kind:        anomaly_rules.KindMatch,
		Spec: anomaly_rules.Spec{
			Kind:  anomaly_rules.KindMatch,
			Where: []anomaly_rules.Predicate{anomaly_rules.P("endpoint", "contains", "/secret")},
		},
		Enabled: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.ListApplicationRules(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "custom-login-spike" || !list[0].Enabled {
		t.Fatalf("%+v", list)
	}
	got, err := st.SetApplicationRuleEnabled(list[0].ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled {
		t.Fatal("expected disabled")
	}
	if err := st.ReplaceApplicationRules(app.ID, nil); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListApplicationRules(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	if err := st.SaveRuleScan(app.ID, now()); err != nil {
		t.Fatal(err)
	}
	scan, err := st.GetRuleScan(app.ID)
	if err != nil || scan.LastRuleScanAt == nil || scan.LastScannedTs == nil {
		t.Fatalf("%+v %v", scan, err)
	}
}
