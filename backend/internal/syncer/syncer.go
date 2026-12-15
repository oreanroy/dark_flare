package syncer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

func (r *Runner) Run(ctx context.Context, appID string, ck store.Checkpoint) (Result, error) {
	out := Result{Checkpoint: ck}
	if r == nil || r.Store == nil {
		return out, fmt.Errorf("syncer store is required")
	}
	if r.Sink == nil {
		return out, fmt.Errorf("clickhouse writer is required")
	}
	limit := r.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	read := r.Read
	if read == nil {
		read = ingest.ReadLogs
	}

	app, err := r.Store.GetApplication(appID)
	if err != nil {
		return out, err
	}
	if app.ConnectorID == "" || app.ActiveGrammarID == "" || app.ExtractorID == "" {
		return out, fmt.Errorf("application %s is missing connector, parser, or extractor", appID)
	}
	conn, err := r.Store.GetConnector(app.ConnectorID)
	if err != nil {
		return out, err
	}
	conn, err = r.Store.MaterializeConnector(conn)
	if err != nil {
		return out, err
	}
	grammar, err := r.Store.GetGrammar(app.ActiveGrammarID)
	if err != nil {
		return out, err
	}
	extRow, err := r.Store.GetExtractor(appID)
	if err != nil {
		return out, err
	}
	g, err := parsergen.ParseEBNF(grammar.Grammar)
	if err != nil {
		return out, fmt.Errorf("parse grammar: %w", err)
	}
	ext := tool.Extractor{Mapping: extRow.Mapping}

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
	window := connectors.Window{From: from, To: time.Now().UTC(), Limit: limit, AfterOffset: filter.Offset}
	recs, err := read(ctx, conn, window)
	if err != nil {
		return out, err
	}

	appType := app.Type
	if app.Subtype != "" {
		if appType != "" {
			appType += "/"
		}
		appType += app.Subtype
	}

	events := make([]analytics.Event, 0, len(recs))
	last := ck
	for _, rec := range recs {
		if !store.AfterCheckpoint(rec, filter) {
			continue
		}
		out.Lines++
		last = store.Checkpoint{Ts: rec.Timestamp.UTC(), Offset: rec.Offset}
		caps, err := parsergen.Match(g, rec.Line)
		if err != nil {
			out.Failed++
			continue
		}
		out.Parsed++
		meta := ext.Apply(caps)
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
			EventID:         analytics.EventID(app.ID, ts, rec.Line),
			Ts:              ts.UTC(),
			ApplicationID:   app.ID,
			ApplicationType: appType,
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
