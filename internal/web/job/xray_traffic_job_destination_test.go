package job

import (
	"errors"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type destinationCollectorSpy struct {
	calls int
	rows  []*xray.ClientTraffic
	now   time.Time
	err   error
}

func (s *destinationCollectorSpy) Collect(rows []*xray.ClientTraffic, now time.Time) error {
	s.calls++
	s.rows = rows
	s.now = now
	return s.err
}

func TestCollectDestinationTrafficUsesRawSliceWithoutMutation(t *testing.T) {
	rows := []*xray.ClientTraffic{{Email: "alice", Up: 11, Down: 7}}
	spy := &destinationCollectorSpy{err: errors.New("observational failure")}
	now := time.Date(2026, 8, 10, 10, 0, 0, 0, time.UTC)

	err := collectDestinationTraffic(spy, rows, now)
	if !errors.Is(err, spy.err) {
		t.Fatalf("collect error = %v, want %v", err, spy.err)
	}
	if spy.calls != 1 || len(spy.rows) != 1 || spy.rows[0] != rows[0] || !spy.now.Equal(now) {
		t.Fatalf("spy = %+v", spy)
	}
	if rows[0].Up != 11 || rows[0].Down != 7 {
		t.Fatalf("raw traffic was mutated: %+v", rows[0])
	}
}

func TestNewXrayTrafficJobHasDestinationCollector(t *testing.T) {
	if NewXrayTrafficJob().destinationCollector == nil {
		t.Fatal("destination collector is nil")
	}
}
