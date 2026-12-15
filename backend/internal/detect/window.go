package detect

import (
	"time"

	"github.com/darkflare/backend/internal/store"
)

// EventWindow is the exclusive-start event-time range for one analyse run.
// last_checkpoint is the previous max event ts; the next run starts 1ms after it.
func EventWindow(minTs, maxTs time.Time, n uint64, ck store.Checkpoint) (from, to time.Time, ok bool) {
	if n == 0 || maxTs.IsZero() {
		return time.Time{}, time.Time{}, false
	}
	to = maxTs.UTC().Add(time.Millisecond)
	from = minTs.UTC()
	if !ck.Ts.IsZero() {
		from = ck.Ts.UTC().Add(time.Millisecond)
		if !from.Before(to) {
			return time.Time{}, time.Time{}, false
		}
	}
	return from, to, true
}
