package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestAddTrafficAppliesInboundTrafficMultiplier(t *testing.T) {
	db := initTrafficTestDB(t)
	svc := &InboundService{}

	inbound := &model.Inbound{
		UserId:            1,
		Tag:               "multiplied-inbound",
		TrafficMultiplier: 2,
		Enable:            true,
		Port:              43001,
		Protocol:          model.VLESS,
		Settings:          `{"clients":[]}`,
	}
	if err := db.Create(inbound).Error; err != nil {
		t.Fatalf("seed inbound: %v", err)
	}
	if err := db.Create(&xray.ClientTraffic{
		InboundId: inbound.Id,
		Email:     "multiplied@x",
		Enable:    true,
	}).Error; err != nil {
		t.Fatalf("seed client traffic: %v", err)
	}

	if _, _, err := svc.AddTraffic(
		[]*xray.Traffic{{IsInbound: true, Tag: inbound.Tag, Up: 10, Down: 20}},
		[]*xray.ClientTraffic{{Email: "multiplied@x", Up: 3, Down: 5}},
	); err != nil {
		t.Fatalf("AddTraffic: %v", err)
	}

	var gotInbound model.Inbound
	if err := db.Where("id = ?", inbound.Id).First(&gotInbound).Error; err != nil {
		t.Fatalf("reload inbound: %v", err)
	}
	if gotInbound.Up != 20 || gotInbound.Down != 40 {
		t.Fatalf("inbound traffic: up=%d down=%d, want 20/40", gotInbound.Up, gotInbound.Down)
	}

	gotClient := readTraffic(t, db, "multiplied@x")
	if gotClient.Up != 6 || gotClient.Down != 10 {
		t.Fatalf("client traffic: up=%d down=%d, want 6/10", gotClient.Up, gotClient.Down)
	}
}

func TestAddTrafficSaturatesMultipliedTrafficCounters(t *testing.T) {
	db := initTrafficTestDB(t)
	svc := &InboundService{}

	inbound := &model.Inbound{
		UserId:            1,
		Tag:               "saturated-inbound",
		TrafficMultiplier: 2,
		Up:                database.TrafficMax - 5,
		Down:              database.TrafficMax - 5,
		Enable:            true,
		Port:              43002,
		Protocol:          model.VLESS,
		Settings:          `{"clients":[]}`,
	}
	if err := db.Create(inbound).Error; err != nil {
		t.Fatalf("seed inbound: %v", err)
	}
	if err := db.Create(&xray.ClientTraffic{
		InboundId: inbound.Id,
		Email:     "saturated@x",
		Enable:    true,
		Up:        database.TrafficMax - 5,
		Down:      database.TrafficMax - 5,
	}).Error; err != nil {
		t.Fatalf("seed client traffic: %v", err)
	}

	if _, _, err := svc.AddTraffic(
		[]*xray.Traffic{{IsInbound: true, Tag: inbound.Tag, Up: 10, Down: 10}},
		[]*xray.ClientTraffic{{Email: "saturated@x", Up: 10, Down: 10}},
	); err != nil {
		t.Fatalf("AddTraffic: %v", err)
	}

	var gotInbound model.Inbound
	if err := db.Where("id = ?", inbound.Id).First(&gotInbound).Error; err != nil {
		t.Fatalf("reload inbound: %v", err)
	}
	if gotInbound.Up != database.TrafficMax || gotInbound.Down != database.TrafficMax {
		t.Fatalf("inbound traffic: up=%d down=%d, want saturation at %d", gotInbound.Up, gotInbound.Down, database.TrafficMax)
	}

	gotClient := readTraffic(t, db, "saturated@x")
	if gotClient.Up != database.TrafficMax || gotClient.Down != database.TrafficMax {
		t.Fatalf("client traffic: up=%d down=%d, want saturation at %d", gotClient.Up, gotClient.Down, database.TrafficMax)
	}
}

func TestSetRemoteTrafficRetainsMultiplierOnAdoptionAndUpdate(t *testing.T) {
	setupConflictDB(t)
	svc := &InboundService{}
	for _, tc := range []struct{ value, want float64 }{{2.5, 2.5}, {3, 3}, {0, 1}} {
		snapshot := &runtime.TrafficSnapshot{Inbounds: []*model.Inbound{{
			Tag: "node-multiplier", Port: 43003, Protocol: model.VLESS, Enable: true,
			Settings: `{"clients":[]}`, TrafficMultiplier: tc.value,
		}}}
		if _, err := svc.setRemoteTrafficLocked(1, snapshot, false, false); err != nil {
			t.Fatal(err)
		}
		var stored model.Inbound
		if err := database.GetDB().Where("node_id = ?", 1).First(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if stored.TrafficMultiplier != tc.want {
			t.Fatalf("multiplier = %v, want %v", stored.TrafficMultiplier, tc.want)
		}
	}
}
