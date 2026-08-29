package sub

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestJSONConfigOmitsMieru(t *testing.T) {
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
	if len(configs) != 0 {
		t.Fatalf("Mieru must be omitted from Xray JSON, got %s", configs[0])
	}
}
