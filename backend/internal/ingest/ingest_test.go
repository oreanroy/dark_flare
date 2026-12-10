package ingest

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/darkflare/backend/internal/store"
)

func TestSampleFileFallback(t *testing.T) {
	logPath, err := filepath.Abs("../../../assets/samples/apache_logs.txt")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Sample(context.Background(), store.Connector{
		Type:      "file",
		LogSource: logPath,
		Config:    json.RawMessage(`{}`),
	}, SampleRequest{From: time.Now().UTC(), Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 5 {
		t.Fatalf("lines=%d", len(res.Lines))
	}
}
