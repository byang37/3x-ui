package job

import (
	"errors"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"os"
	"os/exec"
	"path/filepath"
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

func TestDestinationCollectorStartsAfterDatabase(t *testing.T) {
	if os.Getenv("XUI_TEST_DESTINATION_STARTUP") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDestinationCollectorStartsAfterDatabase$")
		cmd.Env = append(os.Environ(), "XUI_TEST_DESTINATION_STARTUP=1", "XUI_TEST_DESTINATION_DIR="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("startup regression: %v\n%s", err, out)
		}
		return
	}
	// web constructs the job at package initialization, before main opens the DB.
	job := NewXrayTrafficJob()
	dir := os.Getenv("XUI_TEST_DESTINATION_DIR")
	t.Chdir(dir)
	t.Setenv("XUI_BIN_FOLDER", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"log":{"access":"./access.log"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("access.log", nil, 0600); err != nil {
		t.Fatal(err)
	}
	dbtest.InitDB(t, filepath.Join(dir, "panel.db"))
	if err := collectDestinationTraffic(job.destinationCollector, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	status := service.DefaultDestinationTrafficCollector().Status()
	if !status.Configured || !status.Available {
		t.Fatalf("relative access log unavailable: %+v", status)
	}
}
