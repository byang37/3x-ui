package sub

import (
	"encoding/json"
	"testing"

	"github.com/enfein/mieru/v3/pkg/appctl"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"github.com/enfein/mieru/v3/pkg/common"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func seedMieruSubscriptionInbound(t *testing.T, subID, email, remark, shareAddress string, enabled bool) *model.Inbound {
	t.Helper()
	settings, err := json.Marshal(map[string]any{
		"clients": []map[string]any{{
			"email": email, "password": "secret", "subId": subID, "enable": enabled,
		}},
		"portBindings": []map[string]any{{"port": 17701, "protocol": "TCP"}},
		"mtu":          1400,
	})
	if err != nil {
		t.Fatal(err)
	}
	ib := &model.Inbound{
		UserId: 1, Tag: "mieru-" + email + "-" + shareAddress, Enable: true, Listen: "172.16.4.177",
		Protocol: model.Mieru, Remark: remark, Settings: string(settings), StreamSettings: "{}",
		ShareAddrStrategy: "custom", ShareAddr: shareAddress, SubSortIndex: 1,
	}
	if err := database.GetDB().Create(ib).Error; err != nil {
		t.Fatalf("seed mieru inbound: %v", err)
	}
	client := &model.ClientRecord{}
	if err := database.GetDB().Where("email = ?", email).First(client).Error; err != nil {
		client = &model.ClientRecord{Email: email, SubID: subID, Password: "secret", Enable: enabled}
		if err := database.GetDB().Create(client).Error; err != nil {
			t.Fatalf("seed mieru client: %v", err)
		}
	}
	if !enabled {
		if err := database.GetDB().Model(client).Update("enable", false).Error; err != nil {
			t.Fatalf("disable seeded mieru client: %v", err)
		}
	}
	if err := database.GetDB().Create(&model.ClientInbound{ClientId: client.Id, InboundId: ib.Id}).Error; err != nil {
		t.Fatalf("seed mieru client_inbound: %v", err)
	}
	return ib
}

func TestMieruJSONServiceMakesDuplicateProfileNamesUnique(t *testing.T) {
	seedSubDB(t)
	seedMieruSubscriptionInbound(t, "s1", "alice", "shared", "cm.example.com", true)
	seedMieruSubscriptionInbound(t, "s1", "alice", "shared", "cu.example.com", true)

	raw, _, err := NewMieruJSONService(NewSubService("")).GetJSON("s1", "panel.example.com")
	if err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	config := &appctlpb.ClientConfig{}
	if err := common.UnmarshalJSON([]byte(raw), config); err != nil {
		t.Fatalf("parse JSON: %v", err)
	}
	if len(config.GetProfiles()) != 2 {
		t.Fatalf("profiles = %d, want 2", len(config.GetProfiles()))
	}
	if got := config.GetProfiles()[0].GetProfileName(); got != "shared-alice" {
		t.Fatalf("first profile name = %q", got)
	}
	if got := config.GetProfiles()[1].GetProfileName(); got != "shared-alice (2)" {
		t.Fatalf("second profile name = %q", got)
	}
}

func TestMieruJSONServiceReturnsOfficialConfigForEnabledMieruClients(t *testing.T) {
	seedSubDB(t)
	seedMieruSubscriptionInbound(t, "s1", "alice", "CM entry", "211.136.122.188", true)
	seedSubInbound(t, "s1", "vless", 443, 2, `{"network":"tcp","security":"none"}`)

	raw, header, err := NewMieruJSONService(NewSubService("")).GetJSON("s1", "panel.example.com")
	if err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if raw == "" || header == "" {
		t.Fatalf("GetJSON returned empty body/header: body=%q header=%q", raw, header)
	}
	config := &appctlpb.ClientConfig{}
	if err := common.UnmarshalJSON([]byte(raw), config); err != nil {
		t.Fatalf("official parser rejected JSON: %v\n%s", err, raw)
	}
	if err := appctl.ValidateFullClientConfig(config); err != nil {
		t.Fatalf("official validator rejected JSON: %v\n%s", err, raw)
	}
	if len(config.GetProfiles()) != 1 {
		t.Fatalf("profiles = %d, want only the Mieru profile", len(config.GetProfiles()))
	}
	profile := config.GetProfiles()[0]
	if profile.GetUser().GetName() != "alice" || profile.GetUser().GetPassword() != "secret" {
		t.Fatalf("profile user = %+v", profile.GetUser())
	}
	server := profile.GetServers()[0]
	if server.GetIpAddress() != "211.136.122.188" || server.GetPortBindings()[0].GetPort() != 17701 {
		t.Fatalf("published server = %+v", server)
	}
}

func TestMieruJSONServiceReturnsNoContentWithoutEnabledMieruClient(t *testing.T) {
	seedSubDB(t)
	seedSubInbound(t, "s1", "vless", 443, 1, `{"network":"tcp","security":"none"}`)
	seedMieruSubscriptionInbound(t, "s1", "disabled-mieru", "disabled", "211.136.122.188", false)

	raw, header, err := NewMieruJSONService(NewSubService("")).GetJSON("s1", "panel.example.com")
	if err != nil {
		t.Fatalf("GetJSON: %v", err)
	}
	if raw != "" || header != "" {
		t.Fatalf("disabled/non-Mieru subscription returned body/header: %q %q", raw, header)
	}
}
