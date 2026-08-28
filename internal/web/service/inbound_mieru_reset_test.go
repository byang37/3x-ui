package service

import (
	"fmt"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	webruntime "github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestMieruTrafficResetsPropagateThroughLocalRuntime(t *testing.T) {
	setupSettingTestDB(t)
	inbound := &model.Inbound{
		Tag:      "mieru-reset",
		Enable:   true,
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&xray.ClientTraffic{InboundId: inbound.Id, Email: "alice", Enable: true, Up: 11, Down: 13}).Error; err != nil {
		t.Fatal(err)
	}

	previous := webruntime.GetManager()
	manager := webruntime.NewManager(webruntime.LocalDeps{})
	fake := &fakeNodeRuntime{}
	manager.SetLocalRuntimeOverride(fake)
	webruntime.SetManager(manager)
	t.Cleanup(func() { webruntime.SetManager(previous) })
	service := &InboundService{}

	if _, err := service.ResetClientTraffic(inbound.Id, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := service.ResetInboundTraffic(inbound.Id); err != nil {
		t.Fatal(err)
	}
	if err := service.ResetAllTraffics(); err != nil {
		t.Fatal(err)
	}
	if fake.resetClient.Load() != 1 || fake.resetInbound.Load() != 1 || fake.resetAll.Load() != 1 {
		t.Fatalf("resets = client:%d inbound:%d all:%d", fake.resetClient.Load(), fake.resetInbound.Load(), fake.resetAll.Load())
	}
}

func TestMieruResetByEmailPropagatesToEveryLocalInbound(t *testing.T) {
	setupSettingTestDB(t)
	for index, port := range []int{443, 8443} {
		inbound := &model.Inbound{
			Tag:      fmt.Sprintf("mieru-reset-%d", index),
			Enable:   true,
			Port:     port,
			Protocol: model.Mieru,
			Settings: fmt.Sprintf(`{"clients":[{"email":"alice","password":"secret","enable":true}],"portBindings":[{"port":%d,"protocol":"TCP"}]}`, port),
		}
		if err := database.GetDB().Create(inbound).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.GetDB().Create(&xray.ClientTraffic{InboundId: 1, Email: "alice", Enable: true, Up: 11}).Error; err != nil {
		t.Fatal(err)
	}
	previous := webruntime.GetManager()
	manager := webruntime.NewManager(webruntime.LocalDeps{})
	fake := &fakeNodeRuntime{}
	manager.SetLocalRuntimeOverride(fake)
	webruntime.SetManager(manager)
	t.Cleanup(func() { webruntime.SetManager(previous) })

	if err := (&InboundService{}).ResetClientTrafficByEmail("alice"); err != nil {
		t.Fatal(err)
	}
	if fake.resetClient.Load() != 2 {
		t.Fatalf("reset client count = %d, want 2", fake.resetClient.Load())
	}
}
