package analytics

import (
	"time"

	"github.com/cespare/xxhash/v2"
)

// EventID is xxHash64(application_id, ts, raw log line). Same source line replays to the same key.
func EventID(applicationID string, ts time.Time, line string) uint64 {
	h := xxhash.New()
	_, _ = h.WriteString(applicationID)
	_, _ = h.WriteString("\n")
	_, _ = h.WriteString(ts.UTC().Format(time.RFC3339Nano))
	_, _ = h.WriteString("\n")
	_, _ = h.WriteString(line)
	return h.Sum64()
}
