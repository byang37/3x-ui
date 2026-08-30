package mieru

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestXrayBridgeInboundUsesPerUserPasswordAuth(t *testing.T) {
	const inboundID = 9000
	ReleaseBridge(inboundID)
	t.Cleanup(func() { ReleaseBridge(inboundID) })
	users := []User{{Name: "alice", Password: "mieru-secret"}, {Name: "bob", Password: "other-secret"}}

	bridge, err := XrayBridgeInbound(inboundID, "cm-entry", users)
	if err != nil {
		t.Fatalf("XrayBridgeInbound: %v", err)
	}
	var settings struct {
		Auth     string              `json:"auth"`
		UDP      bool                `json:"udp"`
		Accounts []map[string]string `json:"accounts"`
	}
	if err := json.Unmarshal(bridge.Settings, &settings); err != nil {
		t.Fatalf("settings: %v", err)
	}
	if settings.Auth != "password" || !settings.UDP || len(settings.Accounts) != 2 {
		t.Fatalf("settings = %+v", settings)
	}
	if settings.Accounts[0]["user"] != "alice" || settings.Accounts[1]["user"] != "bob" {
		t.Fatalf("accounts = %+v", settings.Accounts)
	}
	credential := BridgeCredentialFor(inboundID, users[0])
	if settings.Accounts[0]["pass"] != credential.Password || credential.Username != "alice" {
		t.Fatalf("alice account = %+v, credential = %+v", settings.Accounts[0], credential)
	}
	if credential.Password == users[0].Password || strings.Contains(string(bridge.Settings), users[0].Password) {
		t.Fatal("generated bridge settings exposed the Mieru password")
	}
}

func TestBridgeForIsStableAndLoopbackOnly(t *testing.T) {
	const inboundID = 9001
	ReleaseBridge(inboundID)
	t.Cleanup(func() { ReleaseBridge(inboundID) })

	first, err := BridgeFor(inboundID)
	if err != nil {
		t.Fatalf("BridgeFor first call: %v", err)
	}
	second, err := BridgeFor(inboundID)
	if err != nil {
		t.Fatalf("BridgeFor second call: %v", err)
	}
	if first != second {
		t.Fatalf("endpoint changed from %+v to %+v", first, second)
	}
	if first.Host != "127.0.0.1" || first.Port < 1 || first.Port > 65535 {
		t.Fatalf("endpoint = %+v, want loopback and a valid port", first)
	}
}

func TestBridgeForConcurrentCallsReturnOneEndpoint(t *testing.T) {
	const inboundID = 9002
	ReleaseBridge(inboundID)
	t.Cleanup(func() { ReleaseBridge(inboundID) })

	const callers = 16
	results := make(chan BridgeEndpoint, callers)
	errors := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			endpoint, err := BridgeFor(inboundID)
			results <- endpoint
			errors <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errors)

	for err := range errors {
		if err != nil {
			t.Fatalf("BridgeFor: %v", err)
		}
	}
	var want BridgeEndpoint
	for endpoint := range results {
		if want == (BridgeEndpoint{}) {
			want = endpoint
		}
		if endpoint != want {
			t.Fatalf("endpoint = %+v, want %+v", endpoint, want)
		}
	}
}
