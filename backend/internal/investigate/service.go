package investigate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/anomaly_rules"
	"github.com/darkflare/backend/internal/detect"
	"github.com/darkflare/backend/internal/store"
	"github.com/darkflare/backend/internal/syncer"
)

var ErrInput = errors.New("invalid investigation")

type Syncer interface {
	RunWindow(ctx context.Context, appID string, from, to time.Time) (syncer.Result, error)
	ExtractRecords(ctx context.Context, appID string, from, to time.Time) ([]syncer.Extracted, error)
}

type Scanner interface {
	RunBetween(ctx context.Context, appID string, from, to time.Time, inv detect.Investigation) (detect.ScanResult, []analytics.InvestigationFinding, error)
	ActiveRules(app store.Application) ([]anomaly_rules.Rule, error)
}

type Request struct {
	Name string
	From string
	To   string
	Deep bool
}

type View struct {
	Investigation store.Investigation
	Findings      []analytics.InvestigationFinding
	Incidents     []store.InvestigationIncident
	Payloads      []analytics.Payload
}

type Service struct {
	Store *store.Store
	Sync  Syncer
	Scan  Scanner
	CH    detect.Analytics
}

func (s *Service) List(appID string) ([]store.Investigation, error) {
	if s == nil || s.Store == nil {
		return nil, fmt.Errorf("investigation store is required")
	}
	return s.Store.ListInvestigations(appID)
}

func (s *Service) Get(ctx context.Context, appID, id string) (View, error) {
	inv, err := s.Store.GetInvestigation(appID, id)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, inv)
}

func (s *Service) Delete(ctx context.Context, appID, id string) error {
	inv, err := s.Store.GetInvestigation(appID, id)
	if err != nil {
		return err
	}
	if inv.Status == store.InvestigationRunning {
		return store.ErrInvestigationRunning
	}
	if s.CH != nil {
		if err := s.CH.DeleteInvestigation(ctx, appID, id); err != nil {
			return err
		}
	}
	return s.Store.DeleteInvestigation(appID, id)
}

func (s *Service) Run(ctx context.Context, appID string, req Request) (View, error) {
	if s == nil || s.Store == nil || s.Scan == nil || s.CH == nil {
		return View{}, fmt.Errorf("investigation service is not configured")
	}
	from, to, err := parseWindow(req.From, req.To)
	if err != nil {
		return View{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return View{}, fmt.Errorf("%w: name is required", ErrInput)
	}
	if _, err := s.Store.GetApplication(appID); err != nil {
		return View{}, err
	}
	inv, err := s.Store.CreateInvestigation(store.Investigation{
		ApplicationID: appID,
		Name:          name,
		From:          from,
		To:            to,
		Deep:          req.Deep,
	})
	if err != nil {
		return View{}, err
	}
	view, err := s.execute(ctx, inv, from, to, req.Deep)
	if err != nil {
		_ = s.Store.FailInvestigation(inv.ID, err.Error())
		return View{}, err
	}
	return view, nil
}

func (s *Service) execute(ctx context.Context, inv store.Investigation, from, to time.Time, deep bool) (View, error) {
	min, max, n, err := s.CH.WindowSpan(ctx, inv.ApplicationID, from, to)
	if err != nil {
		return View{}, err
	}
	slices := Missing(min, max, n, from, to)
	synced := 0
	if len(slices) > 0 {
		if s.Sync == nil {
			return View{}, fmt.Errorf("syncer is required")
		}
		for _, sl := range slices {
			res, err := s.Sync.RunWindow(ctx, inv.ApplicationID, sl[0], sl[1])
			if err != nil {
				return View{}, err
			}
			synced += res.Lines
		}
	}
	_, findings, err := s.Scan.RunBetween(ctx, inv.ApplicationID, from, to, detect.Investigation{ID: inv.ID, Name: inv.Name})
	if err != nil {
		return View{}, err
	}
	note := ""
	if deep && hasAttack(findings) {
		if s.Sync == nil {
			return View{}, fmt.Errorf("syncer is required")
		}
		app, err := s.Store.GetApplication(inv.ApplicationID)
		if err != nil {
			return View{}, err
		}
		rules, err := s.Scan.ActiveRules(app)
		if err != nil {
			return View{}, err
		}
		aFrom, aTo := attackBounds(findings, from, to)
		extracted, err := s.Sync.ExtractRecords(ctx, inv.ApplicationID, aFrom, aTo)
		if err != nil {
			return View{}, err
		}
		extra, payloads, deepNote := AnalyzeBodies(rules, inv, findings, extracted)
		note = deepNote
		if err := s.CH.InsertPayloads(ctx, payloads); err != nil {
			return View{}, err
		}
		for i := range extra {
			id, err := s.Store.AttachInvestigationIncident(store.InvestigationHit{
				InvestigationID: inv.ID,
				Name:            inv.Name,
				ApplicationID:   extra[i].ApplicationID,
				RuleID:          extra[i].RuleID,
				RuleName:        extra[i].RuleName,
				Severity:        extra[i].Severity,
				Kind:            extra[i].Kind,
				GroupKey:        extra[i].GroupKey,
				Evidence:        extra[i].Evidence,
				Ts:              extra[i].Ts,
			})
			if err != nil {
				return View{}, err
			}
			extra[i].IncidentID = id
		}
		if err := s.CH.InsertInvestigationFindings(ctx, extra); err != nil {
			return View{}, err
		}
		findings = append(findings, extra...)
	}
	incidents, err := s.Store.ListInvestigationIncidents(inv.ID)
	if err != nil {
		return View{}, err
	}
	if err := s.Store.CompleteInvestigation(inv.ID, store.InvestigationDone{
		SyncedLines:   synced,
		CoverageNote:  coverageNote(slices, synced),
		Note:          note,
		FindingCount:  len(findings),
		IncidentCount: len(incidents),
	}); err != nil {
		return View{}, err
	}
	return s.Get(ctx, inv.ApplicationID, inv.ID)
}

func (s *Service) view(ctx context.Context, inv store.Investigation) (View, error) {
	incidents, err := s.Store.ListInvestigationIncidents(inv.ID)
	if err != nil {
		return View{}, err
	}
	view := View{Investigation: inv, Incidents: incidents, Findings: []analytics.InvestigationFinding{}, Payloads: []analytics.Payload{}}
	if s.CH == nil {
		return view, nil
	}
	findings, err := s.CH.ListInvestigationFindings(ctx, inv.ApplicationID, inv.ID, 500)
	if err != nil {
		return View{}, err
	}
	payloads, err := s.CH.ListPayloads(ctx, inv.ApplicationID, inv.ID)
	if err != nil {
		return View{}, err
	}
	if findings != nil {
		view.Findings = findings
	}
	if payloads != nil {
		view.Payloads = payloads
	}
	return view, nil
}

func parseWindow(fromRaw, toRaw string) (time.Time, time.Time, error) {
	from, err := parseTime(fromRaw)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: start time", ErrInput)
	}
	to, err := parseTime(toRaw)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: end time", ErrInput)
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: end must be after start", ErrInput)
	}
	if to.Sub(from) > 7*24*time.Hour {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: range must be 7 days or less", ErrInput)
	}
	return from, to, nil
}

func parseTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid time")
}

func hasAttack(findings []analytics.InvestigationFinding) bool {
	for _, f := range findings {
		if attackFinding(f) {
			return true
		}
	}
	return false
}

func attackBounds(findings []analytics.InvestigationFinding, from, to time.Time) (time.Time, time.Time) {
	var min, max time.Time
	for _, f := range findings {
		if !attackFinding(f) || f.Ts.IsZero() {
			continue
		}
		if min.IsZero() || f.Ts.Before(min) {
			min = f.Ts
		}
		if f.Ts.After(max) {
			max = f.Ts
		}
	}
	if min.IsZero() {
		return from, to
	}
	return min, max.Add(time.Second)
}
