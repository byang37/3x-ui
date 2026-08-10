package job

import (
	"errors"
	"testing"
)

func TestClientDestinationCompactionJobRunsCompactor(t *testing.T) {
	original := compactClientDestinationTraffic
	t.Cleanup(func() { compactClientDestinationTraffic = original })
	calls := 0
	compactClientDestinationTraffic = func() error {
		calls++
		return errors.New("compaction failed")
	}

	NewClientDestinationCompactionJob().Run()
	if calls != 1 {
		t.Fatalf("compaction calls = %d, want 1", calls)
	}
}
