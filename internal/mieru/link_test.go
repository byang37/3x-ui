package mieru

import (
	"testing"

	"github.com/enfein/mieru/v3/pkg/appctl"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"github.com/enfein/mieru/v3/pkg/common"
)

func TestBuildShareLinksRoundTripsThroughOfficialParser(t *testing.T) {
	const pattern = "CCoQARoECAEQCiIYCAMQASoIMDAwMTAyMDMqCDA0MDUwNjA3"
	links, err := BuildShareLinks(ShareConfig{
		Username:       "alice@example.com",
		Password:       "p@ss:word",
		Address:        "2001:db8::1",
		ProfileName:    "CM entry",
		PortBindings:   []PortBinding{{Port: 443, Protocol: TransportTCP}, {PortRange: "20000-20002", Protocol: TransportUDP}},
		MTU:            1400,
		TrafficPattern: pattern,
	})
	if err != nil {
		t.Fatalf("BuildShareLinks: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("links = %v", links)
	}
	parsed, err := appctl.ParseURLClientConfig(links[0])
	if err != nil {
		t.Fatalf("official parser rejected %q: %v", links[0], err)
	}
	profile := parsed.GetProfiles()[0]
	if profile.GetUser().GetName() != "alice@example.com" || profile.GetUser().GetPassword() != "p@ss:word" {
		t.Fatalf("user = %+v", profile.GetUser())
	}
	if profile.GetProfileName() != "CM entry" || profile.GetMtu() != 1400 || profile.GetTrafficPattern() == nil {
		t.Fatalf("profile = %+v", profile)
	}
	server := profile.GetServers()[0]
	if server.GetIpAddress() != "2001:db8::1" || len(server.GetPortBindings()) != 2 {
		t.Fatalf("server = %+v", server)
	}
	if server.GetPortBindings()[0].GetPort() != 443 || server.GetPortBindings()[0].GetProtocol().String() != "TCP" {
		t.Fatalf("tcp binding = %+v", server.GetPortBindings()[0])
	}
	if server.GetPortBindings()[1].GetPortRange() != "20000-20002" || server.GetPortBindings()[1].GetProtocol().String() != "UDP" {
		t.Fatalf("udp binding = %+v", server.GetPortBindings()[1])
	}
}

func TestBuildClientConfigJSONProducesOfficialFullConfig(t *testing.T) {
	raw, err := BuildClientConfigJSON([]ShareConfig{
		{
			Username:     "alice",
			Password:     "secret",
			Address:      "cm.example.com",
			ProfileName:  "CM entry",
			PortBindings: []PortBinding{{Port: 17701, Protocol: TransportTCP}},
			MTU:          1400,
		},
		{
			Username:     "alice",
			Password:     "secret",
			Address:      "211.136.122.188",
			ProfileName:  "CM backup",
			PortBindings: []PortBinding{{PortRange: "17702-17705", Protocol: TransportUDP}},
		},
	})
	if err != nil {
		t.Fatalf("BuildClientConfigJSON: %v", err)
	}

	config := &appctlpb.ClientConfig{}
	if err := common.UnmarshalJSON(raw, config); err != nil {
		t.Fatalf("official JSON parser rejected config: %v\n%s", err, raw)
	}
	if err := appctl.ValidateFullClientConfig(config); err != nil {
		t.Fatalf("official validator rejected config: %v\n%s", err, raw)
	}
	if config.GetActiveProfile() != "CM entry" || config.GetSocks5Port() != 1080 || config.GetRpcPort() != 0 {
		t.Fatalf("client defaults = active %q, socks5 %d, rpc %d", config.GetActiveProfile(), config.GetSocks5Port(), config.GetRpcPort())
	}
	if len(config.GetProfiles()) != 2 {
		t.Fatalf("profiles = %d, want 2", len(config.GetProfiles()))
	}
	primary := config.GetProfiles()[0]
	if primary.GetUser().GetName() != "alice" || primary.GetUser().GetPassword() != "secret" || primary.GetMtu() != 1400 {
		t.Fatalf("primary profile = %+v", primary)
	}
	if got := primary.GetServers()[0].GetDomainName(); got != "cm.example.com" {
		t.Fatalf("primary domain = %q", got)
	}
	backup := config.GetProfiles()[1].GetServers()[0]
	if backup.GetIpAddress() != "211.136.122.188" || backup.GetPortBindings()[0].GetPortRange() != "17702-17705" {
		t.Fatalf("backup server = %+v", backup)
	}
}
