package anomaly_rules

import "strings"

const (
	KindMatch     = "match"
	KindAggregate = "aggregate"
	SourceBuiltin = "builtin"
	SourceLLM     = "llm"
)

// Predicate is one comparison compiled into ClickHouse SQL.
type Predicate struct {
	Field  string `json:"field,omitempty"`
	Metric string `json:"metric,omitempty"`
	Op     string `json:"op"`
	Value  any    `json:"value"`
}

// Spec is the executable part of a rule. Never raw SQL.
type Spec struct {
	Kind    string      `json:"kind"`
	Window  string      `json:"window,omitempty"`
	GroupBy []string    `json:"group_by,omitempty"`
	Where   []Predicate `json:"where,omitempty"`
	Having  []Predicate `json:"having,omitempty"`
}

// Rule is a detection definition. Builtin rules live in this package;
// extra per-app rules use the same shape in SQLite.
type Rule struct {
	ID            string `json:"id,omitempty"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Severity      string `json:"severity"`
	Kind          string `json:"kind"`
	Framework     string `json:"framework,omitempty"`
	FrameworkID   string `json:"framework_id,omitempty"`
	Source        string `json:"source"`
	Enabled       bool   `json:"enabled"`
	Spec          Spec   `json:"spec"`
	ApplicationID string `json:"application_id,omitempty"`
}

func (r Rule) EffectiveKind() string {
	if r.Kind != "" {
		return r.Kind
	}
	if r.Spec.Kind != "" {
		return r.Spec.Kind
	}
	return KindMatch
}

func slug(parts ...string) string {
	return strings.Join(parts, ".")
}

func R(name, desc, sev, fw, fid, kind string, spec Spec) Rule {
	if spec.Kind == "" {
		spec.Kind = kind
	}
	return Rule{
		ID:          slug(fw, fid, name),
		Name:        name,
		Description: desc,
		Severity:    sev,
		Kind:        kind,
		Framework:   fw,
		FrameworkID: fid,
		Source:      SourceBuiltin,
		Enabled:     true,
		Spec:        spec,
	}
}

func P(field, op string, value any) Predicate {
	return Predicate{Field: field, Op: op, Value: value}
}

func H(metric, field, op string, value any) Predicate {
	return Predicate{Metric: metric, Field: field, Op: op, Value: value}
}

// botUserAgents are crawler and LLM-bot names matched inside User-Agent.
// Scanner tools stay on scanner-user-agent.
var botUserAgents = []string{
	"googlebot", "bingbot", "baiduspider", "yandexbot", "duckduckbot",
	"facebookexternalhit", "twitterbot", "slackbot", "ahrefsbot", "semrushbot",
	"mj12bot", "dotbot", "petalbot", "bytespider", "gptbot", "claudebot",
	"amazonbot", "applebot",
}
