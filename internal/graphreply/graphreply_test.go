package graphreply

import (
	"errors"
	"testing"
	"time"
)

func TestMark(t *testing.T) {
	first := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	cause := errors.New("refused")

	err := Mark(cause, first)
	if at, replied := At(err); !replied || !at.Equal(first) {
		t.Errorf("At = %v, %t; want %v, true", at, replied, first)
	}
	if !errors.Is(err, cause) || err.Error() != cause.Error() {
		t.Errorf("%v does not match, or read as, its cause", err)
	}
	// The inner mark is of the later reply: an operation marks what its last
	// request returned.
	if at, _ := At(Mark(err, first.Add(-time.Second))); !at.Equal(first) {
		t.Errorf("a second Mark gives %v, want the first mark's %v", at, first)
	}

	if err := Mark(nil, first); err != nil {
		t.Errorf("Mark(nil) = %v, want nil", err)
	}
	if _, replied := At(Mark(cause, time.Time{})); replied {
		t.Error("an error marked with no time says that graph-ingest replied")
	}
	if _, replied := At(nil); replied {
		t.Error("nil says that graph-ingest replied")
	}
}
