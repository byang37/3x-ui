package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	destinationOldLine = "2026/08/10 10:00:00.000000 from 1.2.3.4:1 accepted tcp:old.example:443 [in-a >> direct] email: alice"
	destinationNewLine = "2026/08/10 10:01:00.000000 from 1.2.3.4:1 accepted tcp:example.com:443 [in-a >> direct] email: alice"
	destinationIPLine  = "2026/08/10 10:02:00.000000 from 1:1 accepted tcp:203.0.113.7:1 [i >> d] email: a"
)

func openDestinationLogTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "destination.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sqlite handle: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.ClientDestinationLogCursor{}); err != nil {
		t.Fatalf("migrate cursor: %v", err)
	}
	return db
}

func requireDestinationPoll(t *testing.T, reader *destinationLogReader) DestinationLogPoll {
	t.Helper()
	poll, err := reader.Poll()
	if err != nil {
		t.Fatalf("poll destination log: %v", err)
	}
	return poll
}

func writeDestinationFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func appendDestinationFile(t *testing.T, path, content string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open %s for append: %v", path, err)
	}
	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		t.Fatalf("append %s: %v", path, err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

func TestDestinationLogReaderAppendPartialAndResume(t *testing.T) {
	db := openDestinationLogTestDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	writeDestinationFile(t, path, destinationOldLine+"\n")
	resolve := func() (string, error) { return path, nil }
	reader := newDestinationLogReader(db, resolve)
	t.Cleanup(func() { _ = reader.Close() })

	first := requireDestinationPoll(t, reader)
	if !first.Configured || !first.Available || len(first.Observations) != 0 {
		t.Fatalf("first poll = %+v, want configured/available and no backfill", first)
	}

	half := len(destinationNewLine) / 2
	appendDestinationFile(t, path, destinationNewLine[:half])
	if got := requireDestinationPoll(t, reader); len(got.Observations) != 0 {
		t.Fatalf("partial line produced observations: %+v", got.Observations)
	}
	appendDestinationFile(t, path, destinationNewLine[half:]+"\n")
	got := requireDestinationPoll(t, reader)
	if len(got.Observations) != 1 || got.Observations[0].Target != "example.com" {
		t.Fatalf("completed line observations = %+v", got.Observations)
	}

	if err := reader.Close(); err != nil {
		t.Fatalf("close reader: %v", err)
	}
	reader = newDestinationLogReader(db, resolve)
	if got := requireDestinationPoll(t, reader); len(got.Observations) != 0 {
		t.Fatalf("resumed reader replayed observations: %+v", got.Observations)
	}
}

func TestDestinationLogReaderDetectsTruncationAndRotation(t *testing.T) {
	db := openDestinationLogTestDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	writeDestinationFile(t, path, destinationOldLine+"\n")
	resolve := func() (string, error) { return path, nil }
	reader := newDestinationLogReader(db, resolve)
	defer func() { _ = reader.Close() }()
	requireDestinationPoll(t, reader)

	writeDestinationFile(t, path, destinationIPLine+"\n")
	got := requireDestinationPoll(t, reader)
	if len(got.Observations) != 1 || got.Observations[0].Target != "203.0.113.7" {
		t.Fatalf("truncated log observations = %+v", got.Observations)
	}

	if err := reader.Close(); err != nil {
		t.Fatalf("close before rotation: %v", err)
	}
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatalf("rotate access log: %v", err)
	}
	writeDestinationFile(t, path, destinationNewLine+"\n")
	reader = newDestinationLogReader(db, resolve)
	got = requireDestinationPoll(t, reader)
	if len(got.Observations) != 1 || got.Observations[0].Target != "example.com" {
		t.Fatalf("rotated log observations = %+v", got.Observations)
	}
}

func TestDestinationLogReaderBoundsObservationBatch(t *testing.T) {
	db := openDestinationLogTestDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	writeDestinationFile(t, path, "")
	reader := newDestinationLogReader(db, func() (string, error) { return path, nil })
	defer reader.Close()
	requireDestinationPoll(t, reader)

	appendDestinationFile(t, path, strings.Repeat(destinationNewLine+"\n", maxDestinationObservationsPerPoll+1))
	got := requireDestinationPoll(t, reader)
	if len(got.Observations) != maxDestinationObservationsPerPoll {
		t.Fatalf("observation count = %d, want %d", len(got.Observations), maxDestinationObservationsPerPoll)
	}
	if got.DroppedLines != 1 {
		t.Fatalf("dropped lines = %d, want 1", got.DroppedLines)
	}
}

func TestDestinationLogReaderReportsUnavailableConfiguration(t *testing.T) {
	for _, path := range []string{"", "none"} {
		t.Run(path, func(t *testing.T) {
			db := openDestinationLogTestDB(t)
			reader := newDestinationLogReader(db, func() (string, error) { return path, nil })
			got := requireDestinationPoll(t, reader)
			if got.Configured || got.Available {
				t.Fatalf("disabled path %q poll = %+v, want idle status", path, got)
			}
		})
	}
}
