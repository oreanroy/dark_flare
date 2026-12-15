package detect

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/detect/bodyfeat"
	"github.com/darkflare/backend/internal/store"
)

type Scanner struct {
	Store *store.Store
	CH    *analytics.Writer
}

type ScanResult struct {
	Rules      int              `json:"rules"`
	Findings   int              `json:"findings"`
	Skipped    int              `json:"skipped"`
	Incidents  int              `json:"incidents"`
	Checkpoint store.Checkpoint `json:"-"`
}

func (s *Scanner) ActiveRules(app store.Application) ([]anomaly_rules.Rule, error) {
	pack := anomaly_rules.For(app.Type, app.Subtype)
	extras, err := s.Store.ListApplicationRules(app.ID)
	if err != nil {
		return nil, err
	}
	out := make([]anomaly_rules.Rule, 0, len(pack)+len(extras))
	out = append(out, pack...)
	for _, e := range extras {
		if e.Enabled {
			out = append(out, e.AsRule())
		}
	}
	return out, nil
}

func (s *Scanner) Run(ctx context.Context, appID string, ck store.Checkpoint) (ScanResult, error) {
	var res ScanResult
	if s == nil || s.Store == nil {
		return res, fmt.Errorf("scanner store is required")
	}
	if s.CH == nil {
		return res, fmt.Errorf("clickhouse is required to scan")
	}
	app, err := s.Store.GetApplication(appID)
	if err != nil {
		return res, err
	}
	rules, err := s.ActiveRules(app)
	if err != nil {
		return res, err
	}
	allowed := LLMAllowed(nil)
	if schema, err := s.Store.GetMetadataSchema(appID); err == nil {
		allowed = LLMAllowed(schema.Fields)
	}
	minTs, maxTs, n, err := s.CH.EventRange(ctx, app.ID)
	if err != nil {
		return res, err
	}
	from, to, ok := EventWindow(minTs, maxTs, n, ck)
	if !ok {
		return res, nil
	}
	res.Checkpoint = store.Checkpoint{Ts: maxTs.UTC()}

	seenInc := map[string]bool{}
	var findings []analytics.Finding
	for _, r := range rules {
		allow := allowed
		if r.Source != anomaly_rules.SourceLLM {
			allow = nil
		}
		compiled, err := anomaly_rules.Compile(r, allow)
		if err != nil {
			res.Skipped++
			log.Printf("skip rule %s: %v", r.Name, err)
			continue
		}
		res.Rules++
		got, err := s.eval(ctx, app.ID, r, compiled, from, to)
		if err != nil {
			res.Skipped++
			log.Printf("eval rule %s: %v", r.Name, err)
			continue
		}
		findings = append(findings, got...)
	}
	for i := range findings {
		f := &findings[i]
		id, err := s.Store.AttachIncident(store.IncidentHit{
			ApplicationID: f.ApplicationID,
			RuleID:        f.RuleID,
			RuleName:      f.RuleName,
			Severity:      f.Severity,
			Kind:          f.Kind,
			Source:        f.Source,
			GroupKey:      f.GroupKey,
			Evidence:      f.Evidence,
			Ts:            f.Ts,
		})
		if err != nil {
			log.Printf("incident %s: %v", f.RuleID, err)
			continue
		}
		f.IncidentID = id
		if !seenInc[id] {
			seenInc[id] = true
			res.Incidents++
		}
	}
	if err := s.CH.InsertFindings(ctx, findings); err != nil {
		return res, err
	}
	res.Findings = len(findings)
	if _, err := s.Store.CloseQuietIncidents(app.ID, maxTs.UTC(), store.IncidentQuiet); err != nil {
		log.Printf("close quiet incidents %s: %v", app.ID, err)
	}
	return res, nil
}

func (s *Scanner) eval(ctx context.Context, appID string, r anomaly_rules.Rule, c anomaly_rules.Compiled, from, to time.Time) ([]analytics.Finding, error) {
	rows, err := s.CH.Query(ctx, c.SQL, appID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []analytics.Finding
	rid := ruleID(r)
	if c.Kind == anomaly_rules.KindAggregate {
		for rows.Next() {
			var group string
			var count uint64
			var ts time.Time
			if err := rows.Scan(&group, &count, &ts); err != nil {
				return nil, err
			}
			ev, _ := json.Marshal(map[string]any{"group": group, "count": count})
			id := analytics.FindingID(appID, rid, 0, group+"|"+from.Format(time.RFC3339))
			out = append(out, analytics.Finding{
				FindingID:     id,
				Ts:            ts.UTC(),
				ApplicationID: appID,
				RuleID:        rid,
				RuleName:      r.Name,
				Severity:      r.Severity,
				Source:        r.Source,
				Kind:          r.EffectiveKind(),
				GroupKey:      group,
				Evidence:      string(ev),
			})
		}
		return out, rows.Err()
	}
	for rows.Next() {
		var eventID uint64
		var ts time.Time
		var fields string
		if err := rows.Scan(&eventID, &ts, &fields); err != nil {
			return nil, err
		}
		group := actorKey(fields)
		if group == "" {
			group = fmt.Sprintf("event:%d", eventID)
		}
		id := analytics.FindingID(appID, rid, eventID, "")
		out = append(out, analytics.Finding{
			FindingID:     id,
			Ts:            ts.UTC(),
			ApplicationID: appID,
			RuleID:        rid,
			RuleName:      r.Name,
			Severity:      r.Severity,
			Source:        r.Source,
			Kind:          r.EffectiveKind(),
			EventID:       eventID,
			GroupKey:      group,
			Evidence:      clip(fields, 2000),
		})
	}
	return out, rows.Err()
}

func actorKey(fieldsJSON string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(fieldsJSON), &m); err != nil {
		return ""
	}
	for _, k := range []string{"client_ip", "src_ip", "user", "username", "consumer"} {
		switch v := m[k].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func ruleID(r anomaly_rules.Rule) string {
	if r.ID != "" {
		return r.ID
	}
	return r.Name
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func AllowedFields(fields []string) map[string]bool {
	m := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			m[f] = true
		}
	}
	return m
}

func LLMAllowed(fields []string) map[string]bool {
	m := AllowedFields(fields)
	for _, f := range bodyfeat.FieldNames() {
		m[f] = true
	}
	return m
}
