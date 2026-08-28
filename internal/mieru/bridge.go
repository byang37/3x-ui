package mieru

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"

	mierumodel "github.com/enfein/mieru/v3/apis/model"
)

const (
	socksConnect      = 1
	socksUDPAssociate = 3
)

type ProxyRequest struct {
	Command byte
	Raw     []byte
}

func bridgeRequest(ctx context.Context, endpoint BridgeEndpoint, client net.Conn, request ProxyRequest, counter *SessionCounter) error {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	downstream, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(endpoint.Host, fmt.Sprint(endpoint.Port)))
	if err != nil {
		return fmt.Errorf("dial xray SOCKS bridge: %w", err)
	}
	defer downstream.Close()
	if err := negotiateNoAuth(downstream); err != nil {
		return err
	}
	if _, err := downstream.Write(request.Raw); err != nil {
		return fmt.Errorf("write xray SOCKS request: %w", err)
	}

	switch request.Command {
	case socksConnect:
		response, err := mierumodel.ReadSocks5Response(downstream)
		if err != nil {
			return fmt.Errorf("read xray SOCKS response: %w", err)
		}
		if _, err := client.Write(response.Raw); err != nil {
			return fmt.Errorf("write Mieru SOCKS response: %w", err)
		}
		if response.Reply != 0 {
			return fmt.Errorf("xray SOCKS connect failed with reply %d", response.Reply)
		}
		return relayTCP(client, downstream, counter)
	case socksUDPAssociate:
		return bridgeUDP(client, downstream, counter)
	default:
		return fmt.Errorf("unsupported Mieru SOCKS command %d", request.Command)
	}
}

func negotiateNoAuth(conn net.Conn) error {
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		return fmt.Errorf("write xray SOCKS authentication: %w", err)
	}
	response := make([]byte, 2)
	if _, err := io.ReadFull(conn, response); err != nil {
		return fmt.Errorf("read xray SOCKS authentication: %w", err)
	}
	if response[0] != 5 || response[1] != 0 {
		return fmt.Errorf("xray SOCKS rejected no-auth method: %v", response)
	}
	return nil
}
