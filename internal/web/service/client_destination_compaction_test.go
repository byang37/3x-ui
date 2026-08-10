package service

import (
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/gorm"
)

func TestCompactClientDestinationTrafficTiersAndIsIdempotent(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	now := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	clientID, inboundIDs := seedDestinationClient(t, db, "alice", model.Inbound{Tag: "in-a", TrafficMultiplier: 1})
	inboundID := inboundIDs[0]
	rows := []model.ClientDestinationTraffic{
		newCompactionRow(clientID, inboundID, now.Add(-23*time.Hour-55*time.Minute), model.DestinationGranularityFiveMinute, "recent.example", 1, 2, 1, 10),
		newCompactionRow(clientID, inboundID, now.Add(-25*time.Hour-5*time.Minute), model.DestinationGranularityFiveMinute, "hour.example", 3, 4, 2, 20),
		newCompactionRow(clientID, inboundID, now.Add(-25*time.Hour-1*time.Minute), model.DestinationGranularityFiveMinute, "hour.example", 5, 6, 3, 30),
		newCompactionRow(clientID, inboundID, now.Add(-6*24*time.Hour), model.DestinationGranularityHour, "six-day.example", 7, 8, 4, 40),
		newCompactionRow(clientID, inboundID, now.Add(-8*24*time.Hour), model.DestinationGranularityHour, "day.example", 9, 10, 5, 50),
		newCompactionRow(clientID, inboundID, now.Add(-8*24*time.Hour-10*time.Minute), model.DestinationGranularityFiveMinute, "day.example", 11, 12, 6, 60),
		newCompactionRow(clientID, inboundID, now.Add(-31*24*time.Hour), model.DestinationGranularityDay, "expired.example", 100, 200, 7, 70),
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed destination rows: %v", err)
	}

	if err := compactClientDestinationTraffic(db, now); err != nil {
		t.Fatalf("compact: %v", err)
	}
	assertCompactedDestinationRows(t, db, clientID)

	var before []model.ClientDestinationTraffic
	if err := db.Order("id asc").Find(&before).Error; err != nil {
		t.Fatalf("read first compaction: %v", err)
	}
	if err := compactClientDestinationTraffic(db, now); err != nil {
		t.Fatalf("compact second time: %v", err)
	}
	var after []model.ClientDestinationTraffic
	if err := db.Order("id asc").Find(&after).Error; err != nil {
		t.Fatalf("read second compaction: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("second compaction changed row count: %d -> %d", len(before), len(after))
	}
	for i := range before {
		before[i].ID = 0
		after[i].ID = 0
		before[i].InboundID = nil
		after[i].InboundID = nil
		if before[i] != after[i] {
			t.Fatalf("second compaction changed row %d: before=%+v after=%+v", i, before[i], after[i])
		}
	}
}

func newCompactionRow(clientID, inboundID int, at time.Time, granularity, target string, actualUp, actualDown, connections, lastSeen int64) model.ClientDestinationTraffic {
	return model.ClientDestinationTraffic{
		ClientID:        clientID,
		InboundID:       &inboundID,
		InboundKey:      inboundID,
		BucketStart:     at.Unix(),
		Granularity:     granularity,
		Target:          target,
		TargetType:      model.DestinationTypeDomain,
		ActualUp:        actualUp,
		ActualDown:      actualDown,
		BilledUp:        actualUp * 2,
		BilledDown:      actualDown * 2,
		ConnectionCount: connections,
		LastSeen:        lastSeen,
	}
}

func assertCompactedDestinationRows(t *testing.T, db *gorm.DB, clientID int) {
	t.Helper()
	var rows []model.ClientDestinationTraffic
	if err := db.Where("client_id = ?", clientID).Order("target asc").Find(&rows).Error; err != nil {
		t.Fatalf("read compacted rows: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("compacted rows = %+v, want four retained rows", rows)
	}
	byTarget := make(map[string]model.ClientDestinationTraffic, len(rows))
	for _, row := range rows {
		byTarget[row.Target] = row
	}
	if _, exists := byTarget["expired.example"]; exists {
		t.Fatal("expired daily row was retained")
	}
	if got := byTarget["recent.example"]; got.Granularity != model.DestinationGranularityFiveMinute || got.ActualUp != 1 {
		t.Fatalf("recent row = %+v", got)
	}
	if got := byTarget["hour.example"]; got.Granularity != model.DestinationGranularityHour || got.ActualUp != 8 || got.ActualDown != 10 || got.ConnectionCount != 5 || got.LastSeen != 30 {
		t.Fatalf("hour row = %+v", got)
	}
	if got := byTarget["six-day.example"]; got.Granularity != model.DestinationGranularityHour || got.ActualUp != 7 {
		t.Fatalf("six-day row = %+v", got)
	}
	if got := byTarget["day.example"]; got.Granularity != model.DestinationGranularityDay || got.ActualUp != 20 || got.ActualDown != 22 || got.BilledUp != 40 || got.ConnectionCount != 11 || got.LastSeen != 60 {
		t.Fatalf("day row = %+v", got)
	}
}
