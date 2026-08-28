package mieru

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestParseInboundBuildsIndependentMieruConfig(t *testing.T) {
	ib := &model.Inbound{
		Id:       7,
		Tag:      "cm-entry",
		Listen:   "0.0.0.0",
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{
			"clients":[
				{"email":"alice","password":"secret-a","enable":true},
				{"email":"disabled","password":"secret-b","enable":false}
			],
			"portBindings":[
				{"port":443,"protocol":"TCP"},
				{"portRange":"20000-20002","protocol":"UDP"}
			],
			"mtu":1400,
			"userHintIsMandatory":true
		}`,
	}

	got, err := ParseInbound(ib)
	if err != nil {
		t.Fatalf("ParseInbound: %v", err)
	}
	if got.ID != 7 || got.Tag != "cm-entry" || got.Listen != "0.0.0.0" || got.MTU != 1400 {
		t.Fatalf("config identity = %+v", got)
	}
	if !got.UserHintIsMandatory {
		t.Fatal("userHintIsMandatory = false, want true")
	}
	wantUsers := []User{{Name: "alice", Password: "secret-a"}}
	if !reflect.DeepEqual(got.Users, wantUsers) {
		t.Fatalf("users = %#v, want %#v", got.Users, wantUsers)
	}
	wantBindings := []PortBinding{
		{Port: 443, Protocol: TransportTCP},
		{PortRange: "20000-20002", Protocol: TransportUDP},
	}
	if !reflect.DeepEqual(got.PortBindings, wantBindings) {
		t.Fatalf("bindings = %#v, want %#v", got.PortBindings, wantBindings)
	}
}

func TestParseInboundRejectsInvalidUserCredentials(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
	}{
		{name: "empty username", email: "", password: "secret"},
		{name: "long username", email: strings.Repeat("x", 65), password: "secret"},
		{name: "empty password", email: "alice", password: ""},
		{name: "long password", email: "alice", password: strings.Repeat("x", 65)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ib := mieruInboundWithClient(tt.email, tt.password)
			_, err := ParseInbound(ib)
			if !errors.Is(err, ErrInvalidUser) {
				t.Fatalf("error = %v, want ErrInvalidUser", err)
			}
		})
	}
}

func TestParseInboundRejectsInvalidTrafficPattern(t *testing.T) {
	ib := mieruInboundWithClient("alice", "secret")
	ib.Settings = strings.Replace(ib.Settings, `"portBindings"`, `"trafficPattern":"not-base64","portBindings"`, 1)

	_, err := ParseInbound(ib)
	if !errors.Is(err, ErrInvalidTrafficPattern) {
		t.Fatalf("error = %v, want ErrInvalidTrafficPattern", err)
	}
}

func TestExpandBindingsExpandsTransportRanges(t *testing.T) {
	got, err := ExpandBindings([]PortBinding{
		{Port: 443, Protocol: TransportTCP},
		{PortRange: "20000-20002", Protocol: TransportUDP},
	})
	if err != nil {
		t.Fatalf("ExpandBindings: %v", err)
	}
	want := []BoundPort{
		{Port: 443, Protocol: TransportTCP},
		{Port: 20000, Protocol: TransportUDP},
		{Port: 20001, Protocol: TransportUDP},
		{Port: 20002, Protocol: TransportUDP},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ports = %#v, want %#v", got, want)
	}
}

func TestExpandBindingsRejectsInvalidAndDuplicateMembers(t *testing.T) {
	tests := []struct {
		name     string
		bindings []PortBinding
	}{
		{name: "empty", bindings: nil},
		{name: "unknown transport", bindings: []PortBinding{{Port: 443, Protocol: "QUIC"}}},
		{name: "both port forms", bindings: []PortBinding{{Port: 443, PortRange: "444-445", Protocol: TransportTCP}}},
		{name: "reversed range", bindings: []PortBinding{{PortRange: "445-443", Protocol: TransportTCP}}},
		{name: "out of range", bindings: []PortBinding{{Port: 65536, Protocol: TransportUDP}}},
		{name: "duplicate", bindings: []PortBinding{{Port: 443, Protocol: TransportTCP}, {PortRange: "443-444", Protocol: TransportTCP}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ExpandBindings(tt.bindings)
			if !errors.Is(err, ErrInvalidBinding) {
				t.Fatalf("error = %v, want ErrInvalidBinding", err)
			}
		})
	}
}

func TestBuildServerConfigMapsProjectTypesToMieruAPI(t *testing.T) {
	input := InstanceConfig{
		PortBindings: []PortBinding{
			{Port: 443, Protocol: TransportTCP},
			{PortRange: "20000-20002", Protocol: TransportUDP},
		},
		MTU:                 1400,
		UserHintIsMandatory: true,
		Users:               []User{{Name: "alice", Password: "secret-a"}},
	}

	got, err := buildServerConfig(input)
	if err != nil {
		t.Fatalf("buildServerConfig: %v", err)
	}
	config := got.Config
	if config.GetMtu() != 1400 || !config.GetAdvancedSettings().GetUserHintIsMandatory() {
		t.Fatalf("server settings = %+v", config)
	}
	if len(config.GetUsers()) != 1 || config.GetUsers()[0].GetName() != "alice" || config.GetUsers()[0].GetPassword() != "secret-a" {
		t.Fatalf("server users = %+v", config.GetUsers())
	}
	bindings := config.GetPortBindings()
	if len(bindings) != 2 || bindings[0].GetPort() != 443 || bindings[0].GetProtocol().String() != "TCP" {
		t.Fatalf("TCP binding = %+v", bindings)
	}
	if bindings[1].GetPortRange() != "20000-20002" || bindings[1].GetProtocol().String() != "UDP" {
		t.Fatalf("UDP binding = %+v", bindings[1])
	}
}

func mieruInboundWithClient(email, password string) *model.Inbound {
	return &model.Inbound{
		Id:       1,
		Tag:      "mieru-test",
		Listen:   "0.0.0.0",
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"` + email + `","password":"` + password + `","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
}
