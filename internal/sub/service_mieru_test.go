package sub

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestGenMieruLinkIncludesAllBindingsAndClientCredentials(t *testing.T) {
	inbound := &model.Inbound{
		Id:       71,
		Remark:   "CM entry",
		Listen:   "proxy.example.com",
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice@example.com","password":"p@ss:word","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"},{"portRange":"20000-20002","protocol":"UDP"}],"mtu":1400}`,
	}
	service := &SubService{address: "proxy.example.com"}
	link := service.GetLink(inbound, "alice@example.com")
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := parsed.User.Password()
	if parsed.Scheme != "mierus" || parsed.User.Username() != "alice@example.com" || password != "p@ss:word" || parsed.Hostname() != "proxy.example.com" {
		t.Fatalf("link = %q", link)
	}
	query := parsed.Query()
	if !reflect.DeepEqual(query["port"], []string{"443", "20000-20002"}) || !reflect.DeepEqual(query["protocol"], []string{"TCP", "UDP"}) {
		t.Fatalf("query = %v", query)
	}
	if query.Get("mtu") != "1400" || !strings.Contains(query.Get("profile"), "CM entry") {
		t.Fatalf("query = %v", query)
	}
}

func TestGetInboundsBySubIdIncludesMieru(t *testing.T) {
	initSubDB(t)
	inbound := &model.Inbound{
		Tag:      "mieru-sub",
		Enable:   true,
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"secret","enable":true,"subId":"sub-mieru"}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
	if err := database.GetDB().Create(inbound).Error; err != nil {
		t.Fatal(err)
	}
	client := &model.ClientRecord{Email: "alice", SubID: "sub-mieru", Enable: true, Password: "secret"}
	if err := database.GetDB().Create(client).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.ClientInbound{ClientId: client.Id, InboundId: inbound.Id}).Error; err != nil {
		t.Fatal(err)
	}

	got, err := (&SubService{}).getInboundsBySubId("sub-mieru")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Id != inbound.Id {
		t.Fatalf("inbounds = %+v", got)
	}
}
