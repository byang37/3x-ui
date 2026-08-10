package web

import (
	"errors"
	"testing"
)

func TestFlushDestinationTrafficOnShutdownIsNonBlocking(t *testing.T) {
	original := flushDestinationTraffic
	t.Cleanup(func() { flushDestinationTraffic = original })
	calls := 0
	flushDestinationTraffic = func() error {
		calls++
		return errors.New("flush failed")
	}

	flushDestinationTrafficOnShutdown()
	if calls != 1 {
		t.Fatalf("flush calls = %d, want 1", calls)
	}
}
