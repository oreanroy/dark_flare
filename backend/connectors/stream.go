package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Window is the pair of checkpoints used to pull a log slice.
// Bounds are half-open: [From, To). A zero bound is unbounded on that side.
// AfterOffset is the last ingested connector offset at From. Same-second lines
// with Offset <= AfterOffset are skipped so nginx-style shared timestamps do
// not re-ingest or fill Limit with already-seen rows.
type Window struct {
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	Limit       int       `json:"limit,omitempty"`
	AfterOffset int64     `json:"after_offset,omitempty"`
}

func (w Window) Contains(ts time.Time) bool {
	if ts.IsZero() {
		return false
	}
	if !w.From.IsZero() && ts.Before(w.From) {
		return false
	}
	if !w.To.IsZero() && !ts.Before(w.To) {
		return false
	}
	return true
}

// Accept is Contains plus the (ts, offset) cursor. Use this when reading records.
func (w Window) Accept(rec Record) bool {
	ts := rec.Timestamp.UTC()
	if !w.Contains(ts) {
		return false
	}
	if w.AfterOffset <= 0 || w.From.IsZero() {
		return true
	}
	if !ts.Equal(w.From.UTC()) {
		return true
	}
	if rec.Offset == 0 {
		return false
	}
	return rec.Offset > w.AfterOffset
}

func (w Window) Capped(n int) bool {
	return w.Limit > 0 && n >= w.Limit
}

// Record is one log line from a stream.
type Record struct {
	Timestamp time.Time         `json:"timestamp"`
	Line      string            `json:"line"`
	Source    string            `json:"source"`
	Offset    int64             `json:"offset,omitempty"`
	Meta      map[string]string `json:"meta,omitempty"`
}

// Connector pulls log lines between two checkpoints.
type Connector interface {
	Kind() string
	Read(ctx context.Context, window Window) ([]Record, error)
	Close() error
}

type opener func(json.RawMessage) (Connector, error)

var kinds = map[string]opener{}

func Register(kind string, fn func(json.RawMessage) (Connector, error)) {
	kinds[kind] = fn
}

// Open builds a connector from a kind name and JSON config.
func Open(kind string, cfg json.RawMessage) (Connector, error) {
	fn, ok := kinds[kind]
	if !ok {
		return nil, fmt.Errorf("unknown connector %q", kind)
	}
	if len(cfg) == 0 {
		cfg = json.RawMessage(`{}`)
	}
	return fn(cfg)
}

// Kinds lists registered connector names.
func Kinds() []string {
	out := make([]string, 0, len(kinds))
	for k := range kinds {
		out = append(out, k)
	}
	return out
}
