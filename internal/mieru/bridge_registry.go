package mieru

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type BridgeEndpoint struct {
	Host string
	Port int
}

type BridgeCredential struct {
	Username string
	Password string
}

var bridgeCredentialKey = func() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(fmt.Errorf("initialize Mieru bridge credentials: %w", err))
	}
	return key
}()

func BridgeCredentialFor(inboundID int, user User) BridgeCredential {
	mac := hmac.New(sha256.New, bridgeCredentialKey)
	_, _ = mac.Write([]byte(strconv.Itoa(inboundID)))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(user.Name))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(user.Password))
	return BridgeCredential{Username: user.Name, Password: hex.EncodeToString(mac.Sum(nil))}
}

func XrayBridgeInbound(inboundID int, tag string, users []User) (xray.InboundConfig, error) {
	if inboundID <= 0 || tag == "" {
		return xray.InboundConfig{}, fmt.Errorf("invalid mieru bridge input")
	}
	accounts := make([]map[string]string, 0, len(users))
	for _, user := range users {
		credential := BridgeCredentialFor(inboundID, user)
		accounts = append(accounts, map[string]string{"user": credential.Username, "pass": credential.Password})
	}
	settings, err := json.Marshal(map[string]any{"auth": "password", "accounts": accounts, "udp": true})
	if err != nil {
		return xray.InboundConfig{}, fmt.Errorf("encode Mieru bridge settings: %w", err)
	}
	endpoint, err := BridgeFor(inboundID)
	if err != nil {
		return xray.InboundConfig{}, err
	}
	return xray.InboundConfig{
		Listen:   json_util.RawMessage(`"127.0.0.1"`),
		Port:     endpoint.Port,
		Protocol: "socks",
		Settings: json_util.RawMessage(settings),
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
