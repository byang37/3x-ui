package mieru

import (
	"context"
	"fmt"
	"net"

	apicommon "github.com/enfein/mieru/v3/apis/common"
	"github.com/enfein/mieru/v3/apis/server"
)

type acceptedConnection struct {
	Conn    net.Conn
	User    string
	Request ProxyRequest
}

type runtimeServer interface {
	Start() error
	Accept() (acceptedConnection, error)
	Stop() error
}

type officialRuntimeServer struct {
	config InstanceConfig
	server server.Server
}

func newOfficialRuntimeServer(config InstanceConfig) (runtimeServer, error) {
	return &officialRuntimeServer{config: config, server: server.NewServer()}, nil
}

func (s *officialRuntimeServer) Start() error {
	config, err := buildServerConfig(s.config)
	if err != nil {
		return err
	}
	factory := &boundListenerFactory{host: s.config.Listen}
	config.StreamListenerFactory = factory
	config.PacketListenerFactory = factory
	if err := s.server.Store(config); err != nil {
		return fmt.Errorf("store Mieru server config: %w", err)
	}
	if err := s.server.Start(); err != nil {
		return fmt.Errorf("start Mieru server: %w", err)
	}
	return nil
}

func (s *officialRuntimeServer) Accept() (acceptedConnection, error) {
	conn, request, err := s.server.Accept()
	if err != nil {
		return acceptedConnection{}, err
	}
	userContext, ok := conn.(apicommon.UserContext)
	if !ok {
		_ = conn.Close()
		return acceptedConnection{}, fmt.Errorf("accepted Mieru connection has no user context")
	}
	return acceptedConnection{
		Conn: conn,
		User: userContext.UserName(),
		Request: ProxyRequest{
			Command: request.Command,
			Raw:     append([]byte(nil), request.Raw...),
		},
	}, nil
}

func (s *officialRuntimeServer) Stop() error {
	return s.server.Stop()
}

type boundListenerFactory struct {
	host   string
	config net.ListenConfig
}

func (f *boundListenerFactory) Listen(ctx context.Context, network, address string) (net.Listener, error) {
	bound, err := listenerAddress(f.host, address)
	if err != nil {
		return nil, err
	}
	return f.config.Listen(ctx, network, bound)
}

func (f *boundListenerFactory) ListenPacket(ctx context.Context, network, address string) (net.PacketConn, error) {
	bound, err := listenerAddress(f.host, address)
	if err != nil {
		return nil, err
	}
	return f.config.ListenPacket(ctx, network, bound)
}

func listenerAddress(host, address string) (string, error) {
	if host == "" {
		return address, nil
	}
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("parse Mieru listener address %q: %w", address, err)
	}
	return net.JoinHostPort(host, port), nil
}
