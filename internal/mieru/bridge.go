package mieru

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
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

func bridgeRequest(ctx context.Context, endpoint BridgeEndpoint, credential BridgeCredential, client net.Conn, request ProxyRequest, counter *SessionCounter) error {
	dialer := net.Dialer{Timeout: 10 * time.Second}
	downstream, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(endpoint.Host, fmt.Sprint(endpoint.Port)))
	if err != nil {
		return fmt.Errorf("dial xray SOCKS bridge: %w", err)
	}
	defer downstream.Close()
	if err := negotiatePasswordAuth(downstream, credential); err != nil {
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
		if target, targetType, err := destinationFromSocksRequest(request.Raw); err == nil {
			counter.ObserveDestination(target, targetType, time.Now())
		}
		return relayTCP(client, downstream, counter)
	case socksUDPAssociate:
		return bridgeUDP(client, downstream, counter)
	default:
		return fmt.Errorf("unsupported Mieru SOCKS command %d", request.Command)
	}
}

func destinationFromSocksRequest(raw []byte) (string, string, error) {
	request, err := mierumodel.ReadSocks5Request(bytes.NewReader(raw))
	if err != nil {
		return "", "", fmt.Errorf("parse SOCKS request destination: %w", err)
	}
	return normalizeSocksDestination(request.DstAddr)
}

func normalizeSocksDestination(address mierumodel.AddrSpec) (string, string, error) {
	if address.FQDN != "" {
		target := strings.ToLower(strings.TrimSuffix(address.FQDN, "."))
		if !validSocksDomain(target) {
			return "", "", fmt.Errorf("SOCKS destination domain is invalid")
		}
		return target, DestinationTypeDomain, nil
	}
	if address.IP != nil {
		target := address.IP.String()
		if target != "" && !address.IP.IsUnspecified() {
			return target, DestinationTypeIP, nil
		}
	}
	return "", "", fmt.Errorf("SOCKS destination is empty or unspecified")
}

func validSocksDomain(domain string) bool {
	if domain == "" || len(domain) > 253 {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
				return false
			}
		}
	}
	return true
}

func negotiatePasswordAuth(conn net.Conn, credential BridgeCredential) error {
	if credential.Username == "" || len(credential.Username) > 255 || credential.Password == "" || len(credential.Password) > 255 {
		return fmt.Errorf("invalid xray SOCKS bridge credential")
	}
	if _, err := conn.Write([]byte{5, 1, 2}); err != nil {
		return fmt.Errorf("write xray SOCKS authentication: %w", err)
	}
	response := make([]byte, 2)
	if _, err := io.ReadFull(conn, response); err != nil {
		return fmt.Errorf("read xray SOCKS authentication: %w", err)
	}
	if response[0] != 5 || response[1] != 2 {
		return fmt.Errorf("xray SOCKS rejected password method: %v", response)
	}
	request := []byte{1, byte(len(credential.Username))}
	request = append(request, credential.Username...)
	request = append(request, byte(len(credential.Password)))
	request = append(request, credential.Password...)
	if _, err := conn.Write(request); err != nil {
		return fmt.Errorf("write xray SOCKS credentials: %w", err)
	}
	if _, err := io.ReadFull(conn, response); err != nil {
		return fmt.Errorf("read xray SOCKS credential response: %w", err)
	}
	if response[0] != 1 || response[1] != 0 {
		return fmt.Errorf("xray SOCKS rejected bridge credentials")
	}
	return nil
}
