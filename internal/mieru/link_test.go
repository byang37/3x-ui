package mieru

import (
	"testing"

	"github.com/enfein/mieru/v3/pkg/appctl"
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
