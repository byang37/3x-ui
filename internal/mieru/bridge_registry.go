package mieru

import (
	"context"
	"fmt"
	"net"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type BridgeEndpoint struct {
	Host string
	Port int
}

const bridgeSocksSettings = `{"auth":"noauth","udp":true}`

func XrayBridgeInbound(inboundID int, tag string) (xray.InboundConfig, error) {
	if inboundID <= 0 || tag == "" {
		return xray.InboundConfig{}, fmt.Errorf("invalid mieru bridge input")
	}
	endpoint, err := BridgeFor(inboundID)
	if err != nil {
		return xray.InboundConfig{}, err
	}
	return xray.InboundConfig{
		Listen:   json_util.RawMessage(`"127.0.0.1"`),
		Port:     endpoint.Port,
		Protocol: "socks",
		Settings: json_util.RawMessage(bridgeSocksSettings),
		Tag:      tag,
	}, nil
}

var bridges = struct {
	sync.Mutex
	byInbound map[int]BridgeEndpoint
}{byInbound: make(map[int]BridgeEndpoint)}

func BridgeFor(inboundID int) (BridgeEndpoint, error) {
	if inboundID <= 0 {
		return BridgeEndpoint{}, fmt.Errorf("invalid mieru inbound ID %d", inboundID)
	}
	bridges.Lock()
	defer bridges.Unlock()
	if endpoint, ok := bridges.byInbound[inboundID]; ok {
		return endpoint, nil
	}

	for range 32 {
		listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
		if err != nil {
			return BridgeEndpoint{}, fmt.Errorf("allocate mieru bridge for inbound %d: %w", inboundID, err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		if err := listener.Close(); err != nil {
			return BridgeEndpoint{}, fmt.Errorf("release mieru bridge reservation for inbound %d: %w", inboundID, err)
		}
		endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: port}
		if bridgePortAssigned(endpoint) {
			continue
		}
		bridges.byInbound[inboundID] = endpoint
		return endpoint, nil
	}
	return BridgeEndpoint{}, fmt.Errorf("allocate unique mieru bridge for inbound %d", inboundID)
}

func ReleaseBridge(inboundID int) {
	bridges.Lock()
	delete(bridges.byInbound, inboundID)
	bridges.Unlock()
}

func bridgePortAssigned(endpoint BridgeEndpoint) bool {
	for _, assigned := range bridges.byInbound {
		if assigned == endpoint {
			return true
		}
	}
	return false
}
