package investigate

import (
	"fmt"
	"time"
)

const slack = time.Second

// Missing returns the uncovered slices of [from, to). An empty result means the
// stored events already span the request, within one second.
func Missing(min, max time.Time, n uint64, from, to time.Time) [][2]time.Time {
	if n == 0 || min.IsZero() || max.IsZero() {
		return [][2]time.Time{{from, to}}
	}
	var out [][2]time.Time
	if min.After(from.Add(slack)) {
		out = append(out, [2]time.Time{from, min})
	}
	if max.Before(to.Add(-slack)) && max.Before(to) {
		out = append(out, [2]time.Time{max, to})
	}
	return out
}

func coverageNote(slices [][2]time.Time, synced int) string {
	if len(slices) == 0 {
		return "logs already cover this window"
	}
	return fmt.Sprintf("synced %d lines", synced)
}
