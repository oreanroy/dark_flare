package investigate

import (
	"strconv"
	"strings"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/detect/bodyfeat"
	"github.com/darkflare/backend/internal/store"
	"github.com/darkflare/backend/internal/syncer"
)

const deepEvidence = `{"deep":true}`

// AnalyzeBodies keeps a masked request and response for high or critical match
// findings and evaluates body-indicator rules against that masked text.
func AnalyzeBodies(rules []anomaly_rules.Rule, inv store.Investigation, findings []analytics.InvestigationFinding, extracted []syncer.Extracted) (extra []analytics.InvestigationFinding, payloads []analytics.Payload, note string) {
	attacks := map[uint64]analytics.InvestigationFinding{}
	for _, f := range findings {
		if !attackFinding(f) {
			continue
		}
		if _, ok := attacks[f.EventID]; !ok {
			attacks[f.EventID] = f
		}
	}
	if len(attacks) == 0 {
		return nil, nil, ""
	}
	byEvent := map[uint64]syncer.Extracted{}
	for _, ex := range extracted {
		if _, ok := attacks[ex.EventID]; ok {
			byEvent[ex.EventID] = ex
		}
	}
	missing := 0
	for id, f := range attacks {
		ex, ok := byEvent[id]
		if !ok {
			missing++
			continue
		}
		reqRaw := bodyfeat.FieldValue(ex.Meta, bodyfeat.RequestFields)
		respRaw := bodyfeat.FieldValue(ex.Meta, bodyfeat.ResponseFields)
		if strings.TrimSpace(reqRaw) == "" && strings.TrimSpace(respRaw) == "" {
			missing++
			continue
		}
		req := bodyfeat.Prepare(reqRaw)
		resp := bodyfeat.Prepare(respRaw)
		payloads = append(payloads, analytics.Payload{
			InvestigationID:   inv.ID,
			InvestigationName: inv.Name,
			EventID:           id,
			Ts:                f.Ts,
			ApplicationID:     inv.ApplicationID,
			RequestMasked:     req.Text,
			ResponseMasked:    resp.Text,
			RequestTruncated:  req.Truncated,
			ResponseTruncated: resp.Truncated,
		})
		indicators := bodyfeat.Indicators(req.Text + "\n" + resp.Text)
		for _, rule := range rules {
			if !referencesBody(rule) || !matchWhere(rule.Spec.Where, indicators) {
				continue
			}
			rid := rule.ID
			if rid == "" {
				rid = rule.Name
			}
			extra = append(extra, analytics.InvestigationFinding{
				Finding: analytics.Finding{
					FindingID:     analytics.FindingID(inv.ApplicationID, rid, id, "deep"),
					Ts:            f.Ts,
					ApplicationID: inv.ApplicationID,
					RuleID:        rid,
					RuleName:      rule.Name,
					Severity:      rule.Severity,
					Source:        rule.Source,
					Kind:          rule.EffectiveKind(),
					EventID:       id,
					GroupKey:      f.GroupKey,
					Evidence:      deepEvidence,
				},
				InvestigationID:   inv.ID,
				InvestigationName: inv.Name,
			})
		}
	}
	if missing > 0 {
		note = strconv.Itoa(missing) + " attack events had no request or response fields"
	}
	return extra, payloads, note
}

func attackFinding(f analytics.InvestigationFinding) bool {
	if f.EventID == 0 || f.Kind != anomaly_rules.KindMatch {
		return false
	}
	switch strings.ToLower(f.Severity) {
	case "high", "critical":
		return true
	default:
		return false
	}
}

func referencesBody(r anomaly_rules.Rule) bool {
	if r.EffectiveKind() != anomaly_rules.KindMatch {
		return false
	}
	for _, p := range r.Spec.Where {
		if strings.HasPrefix(p.Field, "body_") || strings.HasPrefix(p.Field, "pii_") {
			return true
		}
	}
	return false
}

func matchWhere(preds []anomaly_rules.Predicate, fields map[string]string) bool {
	if len(preds) == 0 {
		return false
	}
	for _, p := range preds {
		if !matchPred(p, fields[p.Field]) {
			return false
		}
	}
	return true
}

func matchPred(p anomaly_rules.Predicate, got string) bool {
	op := strings.ToLower(strings.TrimSpace(p.Op))
	want := asString(p.Value)
	switch op {
	case "eq":
		return got == want
	case "ne":
		return got != want
	case "contains":
		return strings.Contains(got, want)
	case "prefix":
		return strings.HasPrefix(got, want)
	case "ilike":
		return strings.Contains(strings.ToLower(got), strings.Trim(strings.ToLower(want), "%"))
	case "gt", "gte", "lt", "lte":
		g, err1 := strconv.ParseFloat(got, 64)
		v, err2 := strconv.ParseFloat(want, 64)
		if err1 != nil || err2 != nil {
			return false
		}
		switch op {
		case "gt":
			return g > v
		case "gte":
			return g >= v
		case "lt":
			return g < v
		default:
			return g <= v
		}
	case "in":
		for _, x := range asList(p.Value) {
			if got == x {
				return true
			}
		}
		return false
	default:
		return false
	}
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
		return ""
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
