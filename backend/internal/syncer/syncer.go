package syncer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/darkflare/backend/connectors"
	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/detect/bodyfeat"
	"github.com/darkflare/backend/internal/ingest"
	"github.com/darkflare/backend/internal/store"
	tool "github.com/darkflare/harness/tools/extractorgen"
	"github.com/darkflare/harness/tools/parsergen"
)

const DefaultLimit = 10000

type Sink interface {
	InsertEvents(ctx context.Context, events []analytics.Event) error
}

type Reader func(ctx context.Context, conn store.Connector, window connectors.Window) ([]connectors.Record, error)

type Runner struct {
	Store *store.Store
	Sink  Sink
	Read  Reader
	Limit int
}

type Result struct {
	Lines      int
	Parsed     int
	Extracted  int
	Failed     int
	Checkpoint store.Checkpoint
}

// Extracted is one parsed line before raw body fields are stripped.
type Extracted struct {
	EventID uint64
	Ts      time.Time
	Meta    map[string]string
}

type loaded struct {
	app     store.Application
	conn    store.Connector
	grammar *parsergen.Grammar
	ext     tool.Extractor
	appType string
}

func (r *Runner) limit() int {
	if r == nil || r.Limit <= 0 {
		return DefaultLimit
	}
	return r.Limit
}

func (r *Runner) Run(ctx context.Context, appID string, ck store.Checkpoint) (Result, error) {
	out := Result{Checkpoint: ck}
	if r == nil || r.Store == nil {
		return out, fmt.Errorf("syncer store is required")
	}
	if r.Sink == nil {
		return out, fmt.Errorf("clickhouse writer is required")
	}
	from := ck.Ts
	filter := ck
	job, jobErr := r.Store.GetSyncJob(appID)
	if jobErr != nil && !errors.Is(jobErr, sql.ErrNoRows) {
		return out, jobErr
	}
	if from.IsZero() {
		filter = store.Checkpoint{}
		if job.SyncFrom != nil && !job.SyncFrom.IsZero() {
			from = job.SyncFrom.UTC()
		}
	}
	window := connectors.Window{From: from, To: time.Now().UTC(), Limit: r.limit(), AfterOffset: filter.Offset}
	res, err := r.pull(ctx, appID, window, filter)
	if err != nil {
		return out, err
	}
	if res.Lines == 0 {
		res.Checkpoint = ck
	}
	return res, nil
}

// RunWindow syncs [from, to) without reading or writing sync_jobs.
func (r *Runner) RunWindow(ctx context.Context, appID string, from, to time.Time) (Result, error) {
	var total Result
	if r == nil || r.Store == nil {
		return total, fmt.Errorf("syncer store is required")
	}
	if r.Sink == nil {
		return total, fmt.Errorf("clickhouse writer is required")
	}
	if !to.After(from) {
		return total, fmt.Errorf("invalid window")
	}
	filter := store.Checkpoint{}
	winFrom := from.UTC()
	winTo := to.UTC()
	for page := 0; page < 50; page++ {
		window := connectors.Window{From: winFrom, To: winTo, Limit: r.limit(), AfterOffset: filter.Offset}
		res, err := r.pull(ctx, appID, window, filter)
		if err != nil {
			return total, err
		}
		total.Lines += res.Lines
		total.Parsed += res.Parsed
		total.Extracted += res.Extracted
		total.Failed += res.Failed
		total.Checkpoint = res.Checkpoint
		if res.Lines < r.limit() || res.Checkpoint.Ts.IsZero() {
			break
		}
		filter = res.Checkpoint
		winFrom = res.Checkpoint.Ts
	}
	return total, nil
}

// ExtractRecords re-reads [from, to) and returns extractor fields before body stripping.
func (r *Runner) ExtractRecords(ctx context.Context, appID string, from, to time.Time) ([]Extracted, error) {
	if r == nil || r.Store == nil {
		return nil, fmt.Errorf("syncer store is required")
	}
	if !to.After(from) {
		return nil, fmt.Errorf("invalid window")
	}
	ld, err := r.load(appID)
	if err != nil {
		return nil, err
	}
	read := r.Read
	if read == nil {
		read = ingest.ReadLogs
	}
	bounds := connectors.Window{From: from.UTC(), To: to.UTC()}
	var out []Extracted
	filter := store.Checkpoint{}
	winFrom := from.UTC()
	for page := 0; page < 50; page++ {
		window := connectors.Window{From: winFrom, To: to.UTC(), Limit: r.limit(), AfterOffset: filter.Offset}
		recs, err := read(ctx, ld.conn, window)
		if err != nil {
			return nil, err
		}
		kept := 0
		var last store.Checkpoint
		for _, rec := range recs {
			if !store.AfterCheckpoint(rec, filter) {
				continue
			}
			kept++
			last = store.Checkpoint{Ts: rec.Timestamp.UTC(), Offset: rec.Offset}
			if !bounds.Contains(rec.Timestamp) {
				continue
			}
			caps, err := parsergen.Match(ld.grammar, rec.Line)
			if err != nil {
				continue
			}
			meta := ld.ext.Apply(caps)
			if len(meta) == 0 {
				continue
			}
			ts := rec.Timestamp
			if ts.IsZero() {
				ts = to
			}
			out = append(out, Extracted{
				EventID: analytics.EventID(ld.app.ID, ts, rec.Line),
				Ts:      ts.UTC(),
				Meta:    maps.Clone(meta),
			})
		}
		if kept < r.limit() || last.Ts.IsZero() {
			break
		}
		filter = last
		winFrom = last.Ts
	}
	return out, nil
}

func (r *Runner) load(appID string) (loaded, error) {
	var ld loaded
	app, err := r.Store.GetApplication(appID)
	if err != nil {
		return ld, err
	}
	if app.ConnectorID == "" || app.ActiveGrammarID == "" || app.ExtractorID == "" {
		return ld, fmt.Errorf("application %s is missing connector, parser, or extractor", appID)
	}
	conn, err := r.Store.GetConnector(app.ConnectorID)
	if err != nil {
		return ld, err
	}
	conn, err = r.Store.MaterializeConnector(conn)
	if err != nil {
		return ld, err
	}
	grammar, err := r.Store.GetGrammar(app.ActiveGrammarID)
	if err != nil {
		return ld, err
	}
	extRow, err := r.Store.GetExtractor(appID)
	if err != nil {
		return ld, err
	}
	g, err := parsergen.ParseEBNF(grammar.Grammar)
	if err != nil {
		return ld, fmt.Errorf("parse grammar: %w", err)
	}
	appType := app.Type
	if app.Subtype != "" {
		if appType != "" {
			appType += "/"
		}
		appType += app.Subtype
	}
	ld.app = app
	ld.conn = conn
	ld.grammar = g
	ld.ext = tool.Extractor{Mapping: extRow.Mapping}
	ld.appType = appType
	return ld, nil
}

func (r *Runner) pull(ctx context.Context, appID string, window connectors.Window, filter store.Checkpoint) (Result, error) {
	var out Result
	if r.Sink == nil {
		return out, fmt.Errorf("clickhouse writer is required")
	}
	ld, err := r.load(appID)
	if err != nil {
		return out, err
	}
	read := r.Read
	if read == nil {
		read = ingest.ReadLogs
	}
	recs, err := read(ctx, ld.conn, window)
	if err != nil {
		return out, err
	}
	events := make([]analytics.Event, 0, len(recs))
	last := filter
	for _, rec := range recs {
		if !store.AfterCheckpoint(rec, filter) {
			continue
		}
		out.Lines++
		last = store.Checkpoint{Ts: rec.Timestamp.UTC(), Offset: rec.Offset}
		caps, err := parsergen.Match(ld.grammar, rec.Line)
		if err != nil {
			out.Failed++
			continue
		}
		out.Parsed++
		meta := ld.ext.Apply(caps)
		if len(meta) == 0 {
			out.Failed++
			continue
		}
		for k, v := range bodyfeat.FromMetadata(meta) {
			meta[k] = v
		}
		bodyfeat.StripBodyFields(meta)
		out.Extracted++
		fields, err := json.Marshal(meta)
		if err != nil {
			return out, err
		}
		ts := rec.Timestamp
		if ts.IsZero() {
			ts = window.To
		}
		events = append(events, analytics.Event{
			EventID:         analytics.EventID(ld.app.ID, ts, rec.Line),
			Ts:              ts.UTC(),
			ApplicationID:   ld.app.ID,
			ApplicationType: ld.appType,
			FieldsJSON:      string(fields),
		})
	}
	if err := r.Sink.InsertEvents(ctx, events); err != nil {
		return out, err
	}
	if out.Lines > 0 {
		out.Checkpoint = last
	}
	return out, nil
}
