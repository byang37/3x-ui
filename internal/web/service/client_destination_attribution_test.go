package service

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type queuedDestinationReader struct {
	polls []DestinationLogPoll
}

func (r *queuedDestinationReader) Poll() (DestinationLogPoll, error) {
	if len(r.polls) == 0 {
		return DestinationLogPoll{Configured: true, Available: true}, nil
	}
	poll := r.polls[0]
	r.polls = r.polls[1:]
	return poll, nil
}

func (r *queuedDestinationReader) Close() error { return nil }

func openDestinationCollectorTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "collector.db")), &gorm.Config{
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
	if err := db.AutoMigrate(
		&model.ClientRecord{},
		&model.Inbound{},
		&model.ClientInbound{},
		&model.ClientDestinationTraffic{},
	); err != nil {
		t.Fatalf("migrate collector models: %v", err)
	}
	return db
}

func seedDestinationClient(t *testing.T, db *gorm.DB, email string, inbounds ...model.Inbound) (int, []int) {
	t.Helper()
	client := model.ClientRecord{Email: email}
	if err := db.Create(&client).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}
	ids := make([]int, 0, len(inbounds))
	for i := range inbounds {
		if err := db.Create(&inbounds[i]).Error; err != nil {
			t.Fatalf("create inbound: %v", err)
		}
		ids = append(ids, inbounds[i].Id)
		link := model.ClientInbound{ClientId: client.Id, InboundId: inbounds[i].Id}
		if err := db.Create(&link).Error; err != nil {
			t.Fatalf("attach client: %v", err)
		}
	}
	return client.Id, ids
}

func TestAllocateDestinationBytesConservesDeterministicRemainders(t *testing.T) {
	targets := []weightedDestination{
		{Key: destinationKey{Target: "a.example"}, Weight: 4},
		{Key: destinationKey{Target: "b.example"}, Weight: 2},
	}
	got := allocateDestinationBytes(targets, 11)
	if len(got) != 2 {
		t.Fatalf("allocation count = %d", len(got))
	}
	if got[0].Bytes+got[1].Bytes != 11 {
		t.Fatalf("allocated %d, want 11", got[0].Bytes+got[1].Bytes)
	}
	if got[0].Bytes != 7 || got[1].Bytes != 4 {
		t.Fatalf("allocation = %#v, want 7/4", got)
	}
}

func TestAllocateDestinationBytesHandlesMaximumCounter(t *testing.T) {
	got := allocateDestinationBytes([]weightedDestination{
		{Key: destinationKey{Target: "a.example"}, Weight: 4},
		{Key: destinationKey{Target: "b.example"}, Weight: 2},
	}, math.MaxInt64)
	if len(got) != 2 || got[0].Bytes < 0 || got[1].Bytes < 0 || got[0].Bytes > math.MaxInt64-got[1].Bytes {
		t.Fatalf("unsafe maximum allocation: %#v", got)
	}
	if got[0].Bytes+got[1].Bytes != math.MaxInt64 {
		t.Fatalf("allocated %d, want %d", got[0].Bytes+got[1].Bytes, int64(math.MaxInt64))
	}
}

func TestDestinationCollectorPreservesActualAndAppliesObservedInboundMultiplier(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	_, inboundIDs := seedDestinationClient(t, db, "alice",
		model.Inbound{Tag: "in-a", TrafficMultiplier: 2},
		model.Inbound{Tag: "in-b", TrafficMultiplier: 0.5},
	)
	now := time.Date(2026, 8, 10, 10, 2, 0, 0, time.UTC)
	reader := &queuedDestinationReader{polls: []DestinationLogPoll{{
		Configured: true,
		Available:  true,
		Observations: []DestinationObservation{
			{At: now, Email: "alice", InboundTag: "in-a", Target: "a.example", TargetType: model.DestinationTypeDomain},
			{At: now.Add(-2 * time.Minute), Email: "alice", InboundTag: "in-b", Target: "203.0.113.7", TargetType: model.DestinationTypeIP},
		},
	}}}
	collector := newDestinationTrafficCollector(db, reader)
	if err := collector.Collect([]*xray.ClientTraffic{{Email: "alice", InboundId: inboundIDs[0], Up: 11}}, now); err != nil {
		t.Fatalf("collect: %v", err)
	}
	if err := collector.Collect(nil, now.Truncate(5*time.Minute).Add(5*time.Minute)); err != nil {
		t.Fatalf("flush next bucket: %v", err)
	}

	var rows []model.ClientDestinationTraffic
	if err := db.Order("target asc").Find(&rows).Error; err != nil {
		t.Fatalf("read destination rows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want two destinations", rows)
	}
	if rows[0].Target != "203.0.113.7" || rows[0].ActualUp != 4 || rows[0].BilledUp != 2 || rows[0].InboundKey != inboundIDs[1] {
		t.Errorf("IP row = %+v", rows[0])
	}
	if rows[1].Target != "a.example" || rows[1].ActualUp != 7 || rows[1].BilledUp != 14 || rows[1].InboundKey != inboundIDs[0] {
		t.Errorf("domain row = %+v", rows[1])
	}
	if rows[0].ActualUp+rows[1].ActualUp != 11 {
		t.Fatalf("actual bytes were not conserved: %+v", rows)
	}
	if rows[0].ConnectionCount != 1 || rows[1].ConnectionCount != 1 {
		t.Fatalf("connection counts = %d/%d, want 1/1", rows[0].ConnectionCount, rows[1].ConnectionCount)
	}
}

func TestDestinationCollectorUsesUnknownAfterActiveTargetExpires(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	_, inboundIDs := seedDestinationClient(t, db, "alice", model.Inbound{Tag: "in-a", TrafficMultiplier: 2})
	now := time.Date(2026, 8, 10, 10, 2, 0, 0, time.UTC)
	reader := &queuedDestinationReader{polls: []DestinationLogPoll{{
		Configured:   true,
		Available:    true,
		Observations: []DestinationObservation{{At: now, Email: "alice", InboundTag: "in-a", Target: "a.example", TargetType: model.DestinationTypeDomain}},
	}}}
	collector := newDestinationTrafficCollector(db, reader)
	if err := collector.Collect(nil, now); err != nil {
		t.Fatalf("collect observation: %v", err)
	}
	late := now.Add(11 * time.Minute)
	if err := collector.Collect([]*xray.ClientTraffic{{Email: "alice", InboundId: inboundIDs[0], Down: 9}}, late); err != nil {
		t.Fatalf("collect expired delta: %v", err)
	}
	if err := collector.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	var unknown model.ClientDestinationTraffic
	if err := db.Where("target_type = ?", model.DestinationTypeUnknown).First(&unknown).Error; err != nil {
		t.Fatalf("read unknown row: %v", err)
	}
	if unknown.Target != "" || unknown.ActualDown != 9 || unknown.BilledDown != 18 || unknown.InboundKey != inboundIDs[0] {
		t.Fatalf("unknown row = %+v", unknown)
	}
}

func TestDestinationCollectorAcceptsDirectObservationsWithoutAccessLog(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	_, inboundIDs := seedDestinationClient(t, db, "alice", model.Inbound{Tag: "mieru-in", TrafficMultiplier: 1})
	now := time.Date(2026, 8, 29, 12, 2, 0, 0, time.UTC)
	collector := newDestinationTrafficCollector(db, nil)

	if err := collector.CollectObserved([]DestinationObservation{{
		At: now, Email: "alice", InboundTag: "mieru-in", Target: "example.com", TargetType: model.DestinationTypeDomain,
	}}, []*xray.ClientTraffic{{Email: "alice", InboundId: inboundIDs[0], Up: 12, Down: 34}}, now); err != nil {
		t.Fatalf("collect direct Mieru observation: %v", err)
	}
	if err := collector.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	var row model.ClientDestinationTraffic
	if err := db.Where("target = ?", "example.com").First(&row).Error; err != nil {
		t.Fatalf("read destination row: %v", err)
	}
	if row.InboundKey != inboundIDs[0] || row.ActualUp != 12 || row.ActualDown != 34 || row.ConnectionCount != 1 {
		t.Fatalf("destination row = %+v", row)
	}
}

func TestDestinationCollectorScopesDirectTrafficToObservedInbound(t *testing.T) {
	db := openDestinationCollectorTestDB(t)
	_, inboundIDs := seedDestinationClient(t, db, "alice",
		model.Inbound{Tag: "mieru-a", TrafficMultiplier: 1},
		model.Inbound{Tag: "mieru-b", TrafficMultiplier: 1},
	)
	now := time.Date(2026, 8, 29, 12, 2, 0, 0, time.UTC)
	collector := newDestinationTrafficCollector(db, nil)
	observations := []DestinationObservation{
		{At: now, Email: "alice", InboundTag: "mieru-a", Target: "a.example", TargetType: model.DestinationTypeDomain},
		{At: now, Email: "alice", InboundTag: "mieru-b", Target: "b.example", TargetType: model.DestinationTypeDomain},
	}

	if err := collector.CollectObserved(observations, []*xray.ClientTraffic{{
		Email: "alice", InboundId: inboundIDs[0], Up: 10,
	}}, now); err != nil {
		t.Fatalf("collect direct Mieru observations: %v", err)
	}
	if err := collector.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	var rows []model.ClientDestinationTraffic
	if err := db.Order("target asc").Find(&rows).Error; err != nil {
		t.Fatalf("read destination rows: %v", err)
	}
	if len(rows) != 2 || rows[0].Target != "a.example" || rows[0].ActualUp != 10 || rows[1].Target != "b.example" || rows[1].ActualUp != 0 {
		t.Fatalf("scoped destination rows = %+v", rows)
	}
}

func TestSaturatingDestinationAddDoesNotWrap(t *testing.T) {
	if got := saturatingDestinationAdd(math.MaxInt64-2, 10); got != math.MaxInt64 {
		t.Fatalf("saturating add = %d, want MaxInt64", got)
	}
}
