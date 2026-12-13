package anomaly_rules

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var allowedOps = map[string]bool{
	"eq": true, "ne": true, "contains": true, "ilike": true, "prefix": true,
	"in": true, "gt": true, "gte": true, "lt": true, "lte": true,
	"any_contains": true, "any_ilike": true,
}

// Compiled is a parameterized ClickHouse query for one rule.
type Compiled struct {
	SQL  string
	Args []any
	Kind string
}

func checkAllowed(field string, allowed map[string]bool) error {
	if allowed == nil || field == "" {
		return nil
	}
	if !allowed[field] {
		return fmt.Errorf("unknown field %q", field)
	}
	return nil
}

func fieldIdent(name string) error {
	if name == "" {
		return fmt.Errorf("empty field")
	}
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			continue
		}
		return fmt.Errorf("invalid field %q", name)
	}
	return nil
}

func jsonStr(field string) string {
	return fmt.Sprintf("JSONExtractString(fields, '%s')", field)
}

func jsonNum(field string) string {
	return fmt.Sprintf("toFloat64OrZero(JSONExtractString(fields, '%s'))", field)
}

func quoteLit(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "'", `\'`)
	return "'" + v + "'"
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return fmt.Sprint(v)
	}
}

func asFloat(v any) (float64, error) {
	switch t := v.(type) {
	case float64:
		return t, nil
	case int:
		return float64(t), nil
	case int64:
		return float64(t), nil
	case string:
		return strconv.ParseFloat(t, 64)
	default:
		return strconv.ParseFloat(fmt.Sprint(v), 64)
	}
}

func asList(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			out = append(out, asString(x))
		}
		return out
	default:
		s := asString(v)
		if s == "" {
			return nil
		}
		return []string{s}
	}
}

func predSQL(p Predicate, numeric bool) (string, error) {
	op := strings.ToLower(strings.TrimSpace(p.Op))
	if !allowedOps[op] {
		return "", fmt.Errorf("unsupported op %q", p.Op)
	}
	if p.Field == "" && p.Metric == "" {
		return "", fmt.Errorf("predicate needs field or metric")
	}
	if p.Field != "" {
		if err := fieldIdent(p.Field); err != nil {
			return "", err
		}
	}
	col := jsonStr(p.Field)
	num := jsonNum(p.Field)
	switch op {
	case "eq":
		if numeric {
			n, err := asFloat(p.Value)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s = %s", num, strconv.FormatFloat(n, 'f', -1, 64)), nil
		}
		return fmt.Sprintf("%s = %s", col, quoteLit(asString(p.Value))), nil
	case "ne":
		if numeric {
			n, err := asFloat(p.Value)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s != %s", num, strconv.FormatFloat(n, 'f', -1, 64)), nil
		}
		return fmt.Sprintf("%s != %s", col, quoteLit(asString(p.Value))), nil
	case "contains":
		return fmt.Sprintf("positionCaseInsensitive(%s, %s) > 0", col, quoteLit(asString(p.Value))), nil
	case "ilike":
		return fmt.Sprintf("%s ILIKE %s", col, quoteLit(asString(p.Value))), nil
	case "prefix":
		return fmt.Sprintf("startsWith(%s, %s)", col, quoteLit(asString(p.Value))), nil
	case "in":
		list := asList(p.Value)
		if len(list) == 0 {
			return "", fmt.Errorf("in requires a list")
		}
		parts := make([]string, 0, len(list))
		for _, s := range list {
			parts = append(parts, quoteLit(s))
		}
		return fmt.Sprintf("%s IN (%s)", col, strings.Join(parts, ", ")), nil
	case "gt", "gte", "lt", "lte":
		n, err := asFloat(p.Value)
		if err != nil {
			return "", err
		}
		sym := map[string]string{"gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[op]
		return fmt.Sprintf("%s %s %s", num, sym, strconv.FormatFloat(n, 'f', -1, 64)), nil
	case "any_contains":
		list := asList(p.Value)
		if len(list) == 0 {
			return "", fmt.Errorf("any_contains requires a list")
		}
		parts := make([]string, 0, len(list))
		for _, s := range list {
			parts = append(parts, fmt.Sprintf("positionCaseInsensitive(%s, %s) > 0", col, quoteLit(s)))
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	case "any_ilike":
		list := asList(p.Value)
		if len(list) == 0 {
			return "", fmt.Errorf("any_ilike requires a list")
		}
		parts := make([]string, 0, len(list))
		for _, s := range list {
			parts = append(parts, fmt.Sprintf("%s ILIKE %s", col, quoteLit(s)))
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	}
	return "", fmt.Errorf("unsupported op %q", op)
}

func numericField(p Predicate) bool {
	op := strings.ToLower(p.Op)
	if op == "gt" || op == "gte" || op == "lt" || op == "lte" {
		return true
	}
	if op == "eq" || op == "ne" {
		_, err := asFloat(p.Value)
		if err == nil {
			switch p.Value.(type) {
			case string:
				return false
			default:
				return true
			}
		}
	}
	return false
}

func havingSQL(p Predicate) (string, error) {
	op := strings.ToLower(strings.TrimSpace(p.Op))
	sym := map[string]string{"gt": ">", "gte": ">=", "lt": "<", "lte": "<=", "eq": "="}[op]
	if sym == "" {
		return "", fmt.Errorf("unsupported having op %q", p.Op)
	}
	n, err := asFloat(p.Value)
	if err != nil {
		return "", err
	}
	metric := strings.ToLower(p.Metric)
	var expr string
	switch metric {
	case "count", "":
		expr = "count()"
	case "uniq":
		if err := fieldIdent(p.Field); err != nil {
			return "", err
		}
		expr = fmt.Sprintf("uniqExact(%s)", jsonStr(p.Field))
	default:
		return "", fmt.Errorf("unsupported metric %q", p.Metric)
	}
	return fmt.Sprintf("%s %s %s", expr, sym, strconv.FormatFloat(n, 'f', -1, 64)), nil
}

func ParseWindow(w string) (time.Duration, error) {
	w = strings.TrimSpace(w)
	if w == "" {
		return 0, nil
	}
	if d, err := time.ParseDuration(w); err == nil {
		return d, nil
	}
	return 0, fmt.Errorf("invalid window %q", w)
}

// Compile builds a ClickHouse SELECT. Args: application_id, from, to.
func Compile(r Rule, allowedFields map[string]bool) (Compiled, error) {
	kind := r.EffectiveKind()
	spec := r.Spec
	if spec.Kind == "" {
		spec.Kind = kind
	}
	var where []string
	for _, p := range spec.Where {
		if err := checkAllowed(p.Field, allowedFields); err != nil {
			return Compiled{}, err
		}
		s, err := predSQL(p, numericField(p))
		if err != nil {
			return Compiled{}, err
		}
		where = append(where, s)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " AND " + strings.Join(where, " AND ")
	}

	if kind == KindAggregate {
		if len(spec.GroupBy) == 0 {
			return Compiled{}, fmt.Errorf("aggregate rule %q needs group_by", r.Name)
		}
		if len(spec.GroupBy) > 1 {
			return Compiled{}, fmt.Errorf("aggregate rule %q allows at most one group_by field", r.Name)
		}
		var groups []string
		var selects []string
		for i, g := range spec.GroupBy {
			if err := checkAllowed(g, allowedFields); err != nil {
				return Compiled{}, err
			}
			if err := fieldIdent(g); err != nil {
				return Compiled{}, err
			}
			alias := fmt.Sprintf("g%d", i)
			groups = append(groups, jsonStr(g)+" AS "+alias)
			selects = append(selects, alias)
		}
		var havings []string
		for _, p := range spec.Having {
			if p.Field != "" {
				if err := checkAllowed(p.Field, allowedFields); err != nil {
					return Compiled{}, err
				}
			}
			s, err := havingSQL(p)
			if err != nil {
				return Compiled{}, err
			}
			havings = append(havings, s)
		}
		if len(havings) == 0 {
			return Compiled{}, fmt.Errorf("aggregate rule %q needs having", r.Name)
		}
		sql := fmt.Sprintf(`
SELECT %s, count() AS metric_count, min(parsed_events.ts) AS first_ts
FROM parsed_events
WHERE application_id = ? AND parsed_events.ts >= ? AND parsed_events.ts < ?%s
GROUP BY %s
HAVING %s
LIMIT 500`,
			strings.Join(groups, ", "),
			whereSQL,
			strings.Join(selects, ", "),
			strings.Join(havings, " AND "),
		)
		return Compiled{SQL: sql, Kind: KindAggregate}, nil
	}

	sql := fmt.Sprintf(`
SELECT event_id, ts, fields
FROM parsed_events
WHERE application_id = ? AND parsed_events.ts >= ? AND parsed_events.ts < ?%s
ORDER BY ts
LIMIT 1000`, whereSQL)
	return Compiled{SQL: sql, Kind: KindMatch}, nil
}

// ValidateSpec checks ops/fields for LLM extras. allowedFields nil means skip field allow-list.
func ValidateSpec(spec Spec, allowedFields map[string]bool) error {
	kind := spec.Kind
	if kind == "" {
		kind = KindMatch
	}
	if kind != KindMatch && kind != KindAggregate {
		return fmt.Errorf("kind must be match or aggregate")
	}
	if len(spec.GroupBy) > 1 {
		return fmt.Errorf("at most one group_by field")
	}
	if _, err := ParseWindow(spec.Window); err != nil {
		return err
	}
	if kind == KindMatch && len(spec.Where) == 0 {
		return fmt.Errorf("match rule needs where")
	}
	dummy := Rule{Kind: kind, Spec: spec, Name: "validate"}
	_, err := Compile(dummy, allowedFields)
	return err
}
