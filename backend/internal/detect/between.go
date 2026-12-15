package detect

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/store"
)

// RunBetween evaluates rules on [from, to) and writes findings only to the named investigation.
// It does not move analyse checkpoints, insert heartbeat findings, or close incidents.
func (s *Scanner) RunBetween(ctx context.Context, appID string, from, to time.Time, inv Investigation) (ScanResult, []analytics.InvestigationFinding, error) {
	var res ScanResult
	if s == nil || s.Store == nil {
		return res, nil, fmt.Errorf("scanner store is required")
	}
	if s.CH == nil {
		return res, nil, fmt.Errorf("clickhouse is required to scan")
	}
	if inv.ID == "" || inv.Name == "" {
		return res, nil, fmt.Errorf("investigation id and name are required")
	}
	if !to.After(from) {
		return res, nil, fmt.Errorf("invalid window")
	}
	app, err := s.Store.GetApplication(appID)
	if err != nil {
		return res, nil, err
	}
	rules, err := s.ActiveRules(app)
	if err != nil {
		return res, nil, err
	}
	allowed := LLMAllowed(nil)
	if schema, err := s.Store.GetMetadataSchema(appID); err == nil {
		allowed = LLMAllowed(schema.Fields)
	}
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
	seenInc := map[string]bool{}
	out := make([]analytics.InvestigationFinding, 0, len(findings))
	for i := range findings {
		f := findings[i]
		id, err := s.Store.AttachInvestigationIncident(store.InvestigationHit{
			InvestigationID: inv.ID,
			Name:            inv.Name,
			ApplicationID:   f.ApplicationID,
			RuleID:          f.RuleID,
			RuleName:        f.RuleName,
			Severity:        f.Severity,
			Kind:            f.Kind,
			GroupKey:        f.GroupKey,
			Evidence:        f.Evidence,
			Ts:              f.Ts,
		})
		if err != nil {
			log.Printf("investigation incident %s: %v", f.RuleID, err)
			continue
		}
		f.IncidentID = id
		if !seenInc[id] {
			seenInc[id] = true
			res.Incidents++
		}
		out = append(out, analytics.InvestigationFinding{
			Finding:           f,
			InvestigationID:   inv.ID,
			InvestigationName: inv.Name,
		})
	}
	if err := s.CH.InsertInvestigationFindings(ctx, out); err != nil {
		return res, nil, err
	}
	res.Findings = len(out)
	return res, out, nil
}
