package sub

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestClashOmitsMieruWithoutAffectingSupportedProxy(t *testing.T) {
	service := &SubClashService{}
	subService := &SubService{}
	mieruInbound := &model.Inbound{Protocol: model.Mieru, Listen: "proxy.example.com", Port: 443}
	if proxy := service.buildProxy(subService, mieruInbound, model.Client{Email: "alice", Password: "secret"}, map[string]any{"network": "tcp"}, nil); proxy != nil {
		t.Fatalf("Mieru must be omitted from Clash: %+v", proxy)
	}
	vless := &model.Inbound{Protocol: model.VLESS, Listen: "proxy.example.com", Port: 8443, Settings: `{}`}
	proxy := service.buildProxy(subService, vless, model.Client{Email: "bob", ID: "00000000-0000-0000-0000-000000000001"}, map[string]any{"network": "tcp", "security": "none"}, nil)
	if proxy == nil || proxy["type"] != "vless" {
		t.Fatalf("supported proxy was affected: %+v", proxy)
	}
}
