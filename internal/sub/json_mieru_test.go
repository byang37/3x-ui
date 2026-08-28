package sub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestMieruJSONConfigCarriesShareURL(t *testing.T) {
	inbound := &model.Inbound{
		Id:       72,
		Remark:   "Mieru JSON",
		Listen:   "proxy.example.com",
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	subService := &SubService{address: "proxy.example.com"}
	service := NewSubJsonService("", "", "", subService)
	configs := service.getConfig(subService, inbound, model.Client{Email: "alice", Password: "secret", Enable: true}, "proxy.example.com")
	if len(configs) != 1 {
		t.Fatalf("configs = %d", len(configs))
	}
	var config map[string]any
	if err := json.Unmarshal(configs[0], &config); err != nil {
		t.Fatal(err)
	}
	outbounds, _ := config["outbounds"].([]any)
	first, _ := outbounds[0].(map[string]any)
	settings, _ := first["settings"].(map[string]any)
	link, _ := settings["url"].(string)
	if first["protocol"] != "mieru" || !strings.HasPrefix(link, "mierus://") {
		t.Fatalf("outbound = %+v", first)
	}
}
