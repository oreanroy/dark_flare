package analytics

import (
	"testing"
	"time"
)

func TestEventIDStableAndDistinct(t *testing.T) {
	ts := time.Date(2015, 5, 17, 10, 5, 3, 0, time.UTC)
	line := `127.0.0.1 - - [17/May/2015:10:05:03 +0000] "GET / HTTP/1.1" 200 612`
	a := EventID("app-1", ts, line)
	b := EventID("app-1", ts, line)
	if a == 0 || a != b {
		t.Fatalf("not stable: %d %d", a, b)
	}
	if EventID("app-2", ts, line) == a {
		t.Fatal("app id must change the key")
	}
	if EventID("app-1", ts, line+" ") == a {
		t.Fatal("raw line must change the key")
	}
}
