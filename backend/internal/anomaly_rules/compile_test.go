package anomaly_rules

import (
	"strings"
	"testing"
)

func TestCompileMatchSQL(t *testing.T) {
	r := R("path-traversal", "desc", "high", "owasp", "A01:2021", KindMatch, Spec{
		Where: []Predicate{P("endpoint", "any_contains", []string{"../", "'; DROP TABLE x; --"})},
	})
	got, err := Compile(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindMatch {
		t.Fatalf("kind=%s", got.Kind)
	}
	if !strings.Contains(got.SQL, "JSONExtractString(fields, 'endpoint')") {
		t.Fatalf("sql=%s", got.SQL)
	}
	if !strings.Contains(got.SQL, "positionCaseInsensitive") {
		t.Fatalf("sql=%s", got.SQL)
	}
	if !strings.Contains(got.SQL, `'\'; DROP TABLE x; --'`) {
		t.Fatalf("sql literal not escaped: %s", got.SQL)
	}
	slash, err := Compile(R("trav", "d", "high", "owasp", "A01", KindMatch, Spec{
		Where: []Predicate{P("endpoint", "contains", `..\`)},
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(slash.SQL, `'..\\'`) {
		t.Fatalf("backslash not escaped: %s", slash.SQL)
	}
}

func TestCompileAggregateSQL(t *testing.T) {
	r := R("auth-failure-burst", "desc", "medium", "owasp", "A07:2021", KindAggregate, Spec{
		Window:  "5m",
		GroupBy: []string{"client_ip"},
		Where:   []Predicate{P("status_code", "in", []string{"401", "403"})},
		Having:  []Predicate{H("count", "", "gte", 20)},
	})
	got, err := Compile(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindAggregate {
		t.Fatalf("kind=%s", got.Kind)
	}
	if !strings.Contains(got.SQL, "GROUP BY") || !strings.Contains(got.SQL, "HAVING") || !strings.Contains(got.SQL, "count()") {
		t.Fatalf("sql=%s", got.SQL)
	}
}

func TestValidateSpecRejectsBadOpAndField(t *testing.T) {
	allowed := map[string]bool{"endpoint": true}
	err := ValidateSpec(Spec{
		Kind:  KindMatch,
		Where: []Predicate{P("endpoint", "exec", "rm -rf")},
	}, allowed)
	if err == nil {
		t.Fatal("expected bad op")
	}
	err = ValidateSpec(Spec{
		Kind:  KindMatch,
		Where: []Predicate{P("'; drop table", "eq", "x")},
	}, allowed)
	if err == nil {
		t.Fatal("expected bad field")
	}
	err = ValidateSpec(Spec{
		Kind:  KindMatch,
		Where: []Predicate{P("unknown_field", "eq", "x")},
	}, allowed)
	if err == nil {
		t.Fatal("expected unknown field")
	}
	if err := ValidateSpec(Spec{
		Kind:  KindMatch,
		Where: []Predicate{P("endpoint", "contains", "/admin")},
	}, allowed); err != nil {
		t.Fatal(err)
	}
}

func TestParseWindow(t *testing.T) {
	d, err := ParseWindow("5m")
	if err != nil || d.Minutes() != 5 {
		t.Fatalf("%v %v", d, err)
	}
	if _, err := ParseWindow("nope"); err == nil {
		t.Fatal("expected invalid window")
	}
}
