package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Window is the pair of checkpoints used to pull a log slice.
// Bounds are half-open: [From, To). A zero bound is unbounded on that side.
type Window struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Limit int       `json:"limit,omitempty"`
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
