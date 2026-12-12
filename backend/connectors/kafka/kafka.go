package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/darkflare/backend/connectors"
	kafkago "github.com/segmentio/kafka-go"
)

func init() {
	connectors.Register("kafka", Open)
}

type Config struct {
	Brokers []string `json:"brokers"`
	Topic   string   `json:"topic"`
	Group   string   `json:"group,omitempty"`
}

type Connector struct {
	cfg Config
}

func Open(raw json.RawMessage) (connectors.Connector, error) {
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	if len(cfg.Brokers) == 0 || cfg.Topic == "" {
		return nil, fmt.Errorf("kafka connector: brokers and topic are required")
	}
	return &Connector{cfg: cfg}, nil
}

func (c *Connector) Kind() string { return "kafka" }

func (c *Connector) Close() error { return nil }

func (c *Connector) Read(ctx context.Context, window connectors.Window) ([]connectors.Record, error) {
	r := kafkago.NewReader(kafkago.ReaderConfig{
		Brokers:     c.cfg.Brokers,
		Topic:       c.cfg.Topic,
		GroupID:     c.cfg.Group,
		StartOffset: kafkago.FirstOffset,
	})
	defer r.Close()

	start := window.From
	if start.IsZero() {
		start = time.Unix(0, 0).UTC()
	}
	if err := r.SetOffsetAt(ctx, start); err != nil {
		return nil, err
	}

	var out []connectors.Record
	for {
		if window.Capped(len(out)) {
			break
		}
		msg, err := r.ReadMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			return out, err
		}
		ts := msg.Time
		if ts.IsZero() {
			ts = start
		}
		if !window.To.IsZero() && !ts.Before(window.To) {
			break
		}
		rec := connectors.Record{
			Timestamp: ts,
			Line:      string(msg.Value),
			Source:    c.cfg.Topic,
			Offset:    msg.Offset,
			Meta: map[string]string{
				"partition": fmt.Sprintf("%d", msg.Partition),
				"key":       string(msg.Key),
			},
		}
		if !window.Accept(rec) {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}
