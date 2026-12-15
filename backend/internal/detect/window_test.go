package detect

import (
	"testing"
	"time"

	"github.com/darkflare/backend/internal/store"
)

func TestEventWindowExclusiveCheckpoint(t *testing.T) {
	minTs := time.Date(2015, 5, 17, 8, 0, 0, 0, time.UTC)
	maxTs := time.Date(2015, 6, 4, 7, 0, 0, 0, time.UTC)
	from, to, ok := EventWindow(minTs, maxTs, 10, store.Checkpoint{})
	if !ok || !from.Equal(minTs) || !to.Equal(maxTs.Add(time.Millisecond)) {
		t.Fatalf("first from=%v to=%v ok=%v", from, to, ok)
	}
	from, to, ok = EventWindow(minTs, maxTs, 10, store.Checkpoint{Ts: maxTs})
	if ok {
		t.Fatalf("no new events should skip from=%v to=%v", from, to)
	}
	later := maxTs.Add(2 * time.Second)
	from, to, ok = EventWindow(minTs, later, 11, store.Checkpoint{Ts: maxTs})
	if !ok || !from.Equal(maxTs.Add(time.Millisecond)) || !to.Equal(later.Add(time.Millisecond)) {
		t.Fatalf("next from=%v to=%v ok=%v", from, to, ok)
	}
	_, _, ok = EventWindow(minTs, maxTs, 0, store.Checkpoint{})
	if ok {
		t.Fatal("empty range")
	}
}
