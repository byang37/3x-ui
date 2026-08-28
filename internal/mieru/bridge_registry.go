package mieru

import (
	"fmt"
	"net"
	"sync"
)

type BridgeEndpoint struct {
	Host string
	Port int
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
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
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
