package service

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	webruntime "github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
	"gorm.io/gorm"
)

func TestNormalizeMieruInboundGeneratesURLSafePassword(t *testing.T) {
	inbound := &model.Inbound{
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	if err := normalizeMieruInbound(inbound); err != nil {
		t.Fatalf("normalizeMieruInbound: %v", err)
	}
	var settings struct {
		Clients []model.Client `json:"clients"`
	}
	if err := json.Unmarshal([]byte(inbound.Settings), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Clients) != 1 || settings.Clients[0].Password == "" {
		t.Fatalf("clients = %+v", settings.Clients)
	}
	raw, err := base64.RawURLEncoding.DecodeString(settings.Clients[0].Password)
	if err != nil || len(raw) != 24 {
		t.Fatalf("password is not 24-byte URL-safe random data: len=%d err=%v", len(raw), err)
	}
}

func TestAddInboundClientGeneratesMieruPassword(t *testing.T) {
	setupSettingTestDB(t)
	db := database.GetDB()
	inbound := &model.Inbound{
		Tag:      "mieru-client-add",
		Enable:   true,
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	if err := db.Create(inbound).Error; err != nil {
		t.Fatal(err)
	}
	previous := webruntime.GetManager()
	manager := webruntime.NewManager(webruntime.LocalDeps{})
	manager.SetLocalRuntimeOverride(&fakeNodeRuntime{})
	webruntime.SetManager(manager)
	t.Cleanup(func() { webruntime.SetManager(previous) })

	payload := &model.Inbound{
		Id:       inbound.Id,
		Settings: `{"clients":[{"email":"alice","password":"","enable":true}]}`,
	}
	if _, err := (&ClientService{}).AddInboundClient(&InboundService{}, payload); err != nil {
		t.Fatalf("AddInboundClient: %v", err)
	}
	stored, err := (&InboundService{}).GetInbound(inbound.Id)
	if err != nil {
		t.Fatal(err)
	}
	clients, err := (&InboundService{}).GetClients(stored)
	if err != nil || len(clients) != 1 {
		t.Fatalf("clients = %+v err=%v", clients, err)
	}
	if raw, err := base64.RawURLEncoding.DecodeString(clients[0].Password); err != nil || len(raw) != 24 {
		t.Fatalf("generated password = %q, bytes=%d err=%v", clients[0].Password, len(raw), err)
	}
}

func TestUpdateInboundClientRotatesBlankMieruPassword(t *testing.T) {
	setupSettingTestDB(t)
	previous := webruntime.GetManager()
	manager := webruntime.NewManager(webruntime.LocalDeps{})
	manager.SetLocalRuntimeOverride(&fakeNodeRuntime{})
	webruntime.SetManager(manager)
	t.Cleanup(func() { webruntime.SetManager(previous) })
	inbound := &model.Inbound{
		Tag:      "mieru-client-update",
		Enable:   true,
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"old-secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	created, _, err := (&InboundService{}).AddInbound(inbound)
	if err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	payload := &model.Inbound{
		Id:       created.Id,
		Settings: `{"clients":[{"email":"alice","password":"","enable":true}]}`,
	}
	if _, err := (&ClientService{}).UpdateInboundClient(&InboundService{}, payload, "alice"); err != nil {
		t.Fatalf("UpdateInboundClient: %v", err)
	}
	stored, err := (&InboundService{}).GetInbound(created.Id)
	if err != nil {
		t.Fatal(err)
	}
	clients, err := (&InboundService{}).GetClients(stored)
	if err != nil || len(clients) != 1 {
		t.Fatalf("clients = %+v err=%v", clients, err)
	}
	if clients[0].Password == "old-secret" {
		t.Fatal("blank update must generate a fresh password")
	}
	if raw, err := base64.RawURLEncoding.DecodeString(clients[0].Password); err != nil || len(raw) != 24 {
		t.Fatalf("generated password = %q, bytes=%d err=%v", clients[0].Password, len(raw), err)
	}
}

func TestMieruDepletionReconcilesRuntimeImmediately(t *testing.T) {
	setupSettingTestDB(t)
	previous := webruntime.GetManager()
	manager := webruntime.NewManager(webruntime.LocalDeps{})
	fake := &fakeNodeRuntime{}
	manager.SetLocalRuntimeOverride(fake)
	webruntime.SetManager(manager)
	t.Cleanup(func() { webruntime.SetManager(previous) })
	inbound := &model.Inbound{
		Tag:      "mieru-depleted",
		Enable:   true,
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"secret","enable":true,"totalGB":1}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	created, _, err := (&InboundService{}).AddInbound(inbound)
	if err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	if err := database.GetDB().Model(&xray.ClientTraffic{}).
		Where("email = ?", "alice").
		Updates(map[string]any{"total": 100, "up": 100, "enable": true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		_, _, err := (&InboundService{}).disableInvalidClients(tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if fake.updateInbound.Load() != 1 {
		t.Fatalf("runtime update count = %d, want 1", fake.updateInbound.Load())
	}
	stored, err := (&InboundService{}).GetInbound(created.Id)
	if err != nil {
		t.Fatal(err)
	}
	clients, err := (&InboundService{}).GetClients(stored)
	if err != nil || len(clients) != 1 || clients[0].Enable {
		t.Fatalf("clients = %+v err=%v", clients, err)
	}
}

func TestExpiredMieruInboundStopsLocalRuntime(t *testing.T) {
	setupSettingTestDB(t)
	inbound := &model.Inbound{
		Tag:        "mieru-expired",
		Enable:     true,
		Port:       443,
		Protocol:   model.Mieru,
		ExpiryTime: time.Now().Add(-time.Minute).UnixMilli(),
		Settings:   `{"clients":[{"email":"alice","password":"secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatal(err)
	}
	previous := webruntime.GetManager()
	manager := webruntime.NewManager(webruntime.LocalDeps{})
	fake := &fakeNodeRuntime{}
	manager.SetLocalRuntimeOverride(fake)
	webruntime.SetManager(manager)
	t.Cleanup(func() { webruntime.SetManager(previous) })

	if err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		_, _, err := (&InboundService{}).disableInvalidInbounds(tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if fake.delInbound.Load() != 1 {
		t.Fatalf("runtime delete count = %d, want 1", fake.delInbound.Load())
	}
}
