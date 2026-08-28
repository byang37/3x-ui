package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestDesiredMieruInstancesKeepsOnlyEnabledLocalUsableClients(t *testing.T) {
	setupSettingTestDB(t)
	db := database.GetDB()
	local := &model.Inbound{
		Tag:      "mieru-local",
		Enable:   true,
		Listen:   "0.0.0.0",
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"secret-a","enable":true},{"email":"bob","password":"secret-b","enable":true},{"email":"manual-off","password":"secret-c","enable":false}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	if err := db.Create(local).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&xray.ClientTraffic{InboundId: local.Id, Email: "bob", Enable: false}).Error; err != nil {
		t.Fatal(err)
	}
	disabled := &model.Inbound{Tag: "mieru-disabled", Enable: false, Port: 444, Protocol: model.Mieru, Settings: local.Settings}
	if err := db.Create(disabled).Error; err != nil {
		t.Fatal(err)
	}
	nodeID := 77
	remote := &model.Inbound{Tag: "mieru-remote", Enable: true, Port: 445, Protocol: model.Mieru, Settings: local.Settings, NodeID: &nodeID}
	if err := db.Create(remote).Error; err != nil {
		t.Fatal(err)
	}

	got, err := (&InboundService{}).DesiredMieruInstances()
	if err != nil {
		t.Fatalf("DesiredMieruInstances: %v", err)
	}
	if len(got) != 1 || got[0].ID != local.Id || got[0].Tag != local.Tag {
		t.Fatalf("instances = %+v", got)
	}
	if len(got[0].Users) != 1 || got[0].Users[0].Name != "alice" {
		t.Fatalf("users = %+v, want alice only", got[0].Users)
	}
}
