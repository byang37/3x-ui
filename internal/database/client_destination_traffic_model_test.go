package database

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openDestinationModelTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.ClientDestinationTraffic{},
		&model.ClientDestinationLogCursor{},
	); err != nil {
		t.Fatalf("automigrate destination models: %v", err)
	}
	return db
}

func TestClientDestinationTrafficUniqueBucket(t *testing.T) {
	db := openDestinationModelTestDB(t)
	inboundID := 2
	row := model.ClientDestinationTraffic{
		ClientID:    1,
		InboundID:   &inboundID,
		InboundKey:  inboundID,
		BucketStart: 1_723_244_400,
		Granularity: model.DestinationGranularityFiveMinute,
		Target:      "example.com",
		TargetType:  model.DestinationTypeDomain,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create first bucket: %v", err)
	}
	row.ID = 0
	if err := db.Create(&row).Error; err == nil {
		t.Fatal("duplicate client/inbound/bucket/granularity/target/type must fail")
	}
}

func TestClientDestinationTrafficNullInboundBucketIsUnique(t *testing.T) {
	db := openDestinationModelTestDB(t)
	row := model.ClientDestinationTraffic{
		ClientID:    1,
		InboundID:   nil,
		InboundKey:  0,
		BucketStart: 1_723_244_400,
		Granularity: model.DestinationGranularityFiveMinute,
		Target:      "",
		TargetType:  model.DestinationTypeUnknown,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create first null-inbound bucket: %v", err)
	}
	row.ID = 0
	if err := db.Create(&row).Error; err == nil {
		t.Fatal("duplicate null-inbound bucket must fail")
	}
}

func TestClientDestinationCursorKeyIsUnique(t *testing.T) {
	db := openDestinationModelTestDB(t)
	row := model.ClientDestinationLogCursor{Key: "xray-access"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create first cursor: %v", err)
	}
	if err := db.Create(&row).Error; err == nil {
		t.Fatal("duplicate cursor key must fail")
	}
}
