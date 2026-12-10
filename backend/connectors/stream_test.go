package connectors

import (
	"testing"
	"time"
)

func TestWindowContains(t *testing.T) {
	from := time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC)
	to := time.Date(2015, 5, 17, 10, 0, 0, 0, time.UTC)
	w := Window{From: from, To: to}
	mid := time.Date(2015, 5, 17, 9, 0, 0, 0, time.UTC)
	if !w.Contains(mid) || w.Contains(from.Add(-time.Second)) || w.Contains(to) {
		t.Fatalf("window bounds")
	}
}
