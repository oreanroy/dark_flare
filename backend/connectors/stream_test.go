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

func TestWindowAcceptSameSecondOffset(t *testing.T) {
	ts := time.Date(2015, 5, 17, 10, 5, 3, 0, time.UTC)
	w := Window{From: ts, To: ts.Add(time.Hour), AfterOffset: 10}
	if w.Accept(Record{Timestamp: ts, Offset: 10}) {
		t.Fatal("equal offset at From must skip")
	}
	if !w.Accept(Record{Timestamp: ts, Offset: 11}) {
		t.Fatal("later offset same second must pass")
	}
	if !w.Accept(Record{Timestamp: ts.Add(time.Second), Offset: 1}) {
		t.Fatal("later second must pass")
	}
	if w.Accept(Record{Timestamp: ts, Offset: 0}) {
		t.Fatal("time-only record at From must skip when AfterOffset is set")
	}
}
