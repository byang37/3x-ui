package mieru

import (
	"fmt"
	"net"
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
