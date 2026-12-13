package agent

import (
	"strings"
	"testing"

	"github.com/darkflare/backend/internal/anomaly_rules"
)

func TestParseLLMRulesSkipsInvalidAndBuiltin(t *testing.T) {
	reply := `[
	  {"name":"path-traversal","description":"dup","severity":"high","kind":"match","spec":{"kind":"match","where":[{"field":"endpoint","op":"contains","value":"/x"}]}},
	  {"name":"weird-login","description":"ok","severity":"high","kind":"match","spec":{"kind":"match","where":[{"field":"endpoint","op":"contains","value":"/secret"}]}},
	  {"name":"bad-op","description":"no","severity":"high","kind":"match","spec":{"kind":"match","where":[{"field":"endpoint","op":"exec","value":"x"}]}},
	  {"name":"bad-field","description":"no","severity":"high","kind":"match","spec":{"kind":"match","where":[{"field":"not_a_field","op":"eq","value":"x"}]}}
	]`
	got, err := parseLLMRules(reply, map[string]bool{"endpoint": true}, []string{"path-traversal"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "weird-login" || got[0].Source != anomaly_rules.SourceLLM {
		t.Fatalf("%+v", got)
	}
}

func TestParseLLMRulesNeedsArray(t *testing.T) {
	if _, err := parseLLMRules("nope", map[string]bool{"endpoint": true}, nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestExtractJSONArray(t *testing.T) {
	got := extractJSONArray("here is\n```json\n[{\"a\":1}]\n```")
	if !strings.Contains(got, `"a"`) {
		t.Fatalf("%s", got)
	}
}
