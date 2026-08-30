//go:build linux

package mieru

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/enfein/mieru/v3/apis/client"
	apicommon "github.com/enfein/mieru/v3/apis/common"
	mierumodel "github.com/enfein/mieru/v3/apis/model"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"
)

func TestEmbeddedMieruTCPAttributesPayload(t *testing.T) {
	bridge, targetErr := startIntegrationSocksTarget(t, serveIntegrationTCPTarget)
	port := freeIntegrationPort(t, "tcp4")
	traffic := NewTrafficStore()
	config := integrationInstanceConfig(port, TransportTCP)
	server, err := newOfficialRuntimeServer(config)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := startInstance(config, bridge, server, traffic)
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	c := startIntegrationClient(t, port, TransportTCP)
	conn, err := c.DialContext(context.Background(), &net.TCPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 80})
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write([]byte("upload")); err != nil {
		t.Fatalf("write upload: %v", err)
	}
	download := make([]byte, len("download"))
	if _, err := io.ReadFull(conn, download); err != nil {
		t.Fatalf("read download: %v", err)
	}
	if string(download) != "download" {
		t.Fatalf("download = %q", download)
	}
	_ = conn.Close()
	if err := <-targetErr; err != nil {
		t.Fatalf("SOCKS target: %v", err)
	}
	assertIntegrationTraffic(t, traffic, TrafficDelta{InboundID: 301, Tag: "mieru-integration", Email: "alice", Up: 6, Down: 8})
}

func TestEmbeddedMieruUDPAttributesPayload(t *testing.T) {
	bridge, targetErr := startIntegrationSocksTarget(t, serveIntegrationUDPTarget)
	port := freeIntegrationPort(t, "udp4")
	traffic := NewTrafficStore()
	config := integrationInstanceConfig(port, TransportUDP)
	server, err := newOfficialRuntimeServer(config)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := startInstance(config, bridge, server, traffic)
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	c := startIntegrationClient(t, port, TransportUDP)
	destination := &net.UDPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 53}
	conn, err := c.DialContext(context.Background(), destination)
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	packets := apicommon.NewUDPAssociateWrapper(apicommon.NewPacketOverStreamTunnel(conn))
	if _, err := packets.WriteTo([]byte("ping"), destination); err != nil {
		t.Fatalf("write UDP payload: %v", err)
	}
	download := make([]byte, 64)
	n, from, err := packets.ReadFrom(download)
	if err != nil {
		t.Fatalf("read UDP payload: %v", err)
	}
	if string(download[:n]) != "pong!!" || from.String() != "8.8.8.8:53" {
		t.Fatalf("UDP download = %q from %v", download[:n], from)
	}
	_ = packets.Close()
	if err := <-targetErr; err != nil {
		t.Fatalf("SOCKS target: %v", err)
	}
	assertIntegrationTraffic(t, traffic, TrafficDelta{InboundID: 301, Tag: "mieru-integration", Email: "alice", Up: 4, Down: 6})
}

func TestEmbeddedMieruStopClosesExistingTCPConnection(t *testing.T) {
	bridge, _ := startIntegrationSocksTarget(t, serveIntegrationTCPEchoTarget)
	port := freeIntegrationPort(t, "tcp4")
	config := integrationInstanceConfig(port, TransportTCP)
	server, err := newOfficialRuntimeServer(config)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := startInstance(config, bridge, server, NewTrafficStore())
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	c := startIntegrationClient(t, port, TransportTCP)
	conn, err := c.DialContext(context.Background(), &net.TCPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 80})
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	defer conn.Close()
	assertTCPRoundTrip(t, conn, []byte("one!"))
	if err := server.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("two!")); err == nil {
		response := make([]byte, 4)
		_, err = io.ReadFull(conn, response)
		if err == nil {
			t.Fatalf("existing TCP connection survived Server.Stop(): %q", response)
		}
	}
}

func TestEmbeddedMieruStopClosesExistingUDPAssociation(t *testing.T) {
	bridge, _ := startIntegrationSocksTarget(t, serveIntegrationUDPEchoTarget)
	port := freeIntegrationPort(t, "udp4")
	config := integrationInstanceConfig(port, TransportUDP)
	server, err := newOfficialRuntimeServer(config)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := startInstance(config, bridge, server, NewTrafficStore())
	if err != nil {
		t.Fatalf("startInstance: %v", err)
	}
	t.Cleanup(inst.stop)

	c := startIntegrationClient(t, port, TransportUDP)
	destination := &net.UDPAddr{IP: net.IPv4(1, 2, 3, 4), Port: 53}
	conn, err := c.DialContext(context.Background(), destination)
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	packets := apicommon.NewUDPAssociateWrapper(apicommon.NewPacketOverStreamTunnel(conn))
	defer packets.Close()
	assertUDPRoundTrip(t, packets, destination, []byte("one!"))
	if err := server.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	_ = packets.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := packets.WriteTo([]byte("two!"), destination); err == nil {
		response := make([]byte, 64)
		_, _, err = packets.ReadFrom(response)
		if err == nil {
			t.Fatal("existing UDP association survived Server.Stop()")
		}
	}
}

func integrationInstanceConfig(port int, transport Transport) InstanceConfig {
	return InstanceConfig{
		ID: 301, Tag: "mieru-integration", Listen: "127.0.0.1",
		PortBindings: []PortBinding{{Port: port, Protocol: transport}},
		Users:        []User{{Name: "alice", Password: "integration-password"}},
	}
}

func startIntegrationClient(t *testing.T, port int, transport Transport) client.Client {
	t.Helper()
	protocol := appctlpb.TransportProtocol_TCP
	if transport == TransportUDP {
		protocol = appctlpb.TransportProtocol_UDP
	}
	c := client.NewClient()
	profile := &appctlpb.ClientProfile{
		ProfileName: proto.String("integration"),
		User:        &appctlpb.User{Name: proto.String("alice"), Password: proto.String("integration-password")},
		Servers: []*appctlpb.ServerEndpoint{{
			IpAddress: proto.String("127.0.0.1"),
			PortBindings: []*appctlpb.PortBinding{{
				Port: proto.Int32(int32(port)), Protocol: protocol.Enum(),
			}},
		}},
	}
	if err := c.Store(&client.ClientConfig{Profile: profile}); err != nil {
		t.Fatalf("store client: %v", err)
	}
	if err := c.Start(); err != nil {
		t.Fatalf("start client: %v", err)
	}
	t.Cleanup(func() { _ = c.Stop() })
	return c
}

func freeIntegrationPort(t *testing.T, network string) int {
	t.Helper()
	if network == "tcp4" {
		listener, err := net.Listen(network, "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close()
		return port
	}
	conn, err := net.ListenUDP(network, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	_ = conn.Close()
	return port
}

func startIntegrationSocksTarget(t *testing.T, handler func(net.Conn) error) (BridgeEndpoint, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	errors := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			err = handler(conn)
			_ = conn.Close()
		}
		errors <- err
	}()
	return BridgeEndpoint{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}, errors
}

func integrationSocksHandshake(conn net.Conn) (*mierumodel.Request, error) {
	auth := make([]byte, 3)
	if _, err := io.ReadFull(conn, auth); err != nil {
		return nil, err
	}
	if !bytes.Equal(auth, []byte{5, 1, 2}) {
		return nil, fmt.Errorf("authentication = %v", auth)
	}
	if _, err := conn.Write([]byte{5, 2}); err != nil {
		return nil, err
	}
	credential := BridgeCredentialFor(301, User{Name: "alice", Password: "integration-password"})
	if err := readFakePasswordAuth(conn, credential.Username, credential.Password); err != nil {
		return nil, err
	}
	request := &mierumodel.Request{}
	if err := request.ReadFromSocks5(conn); err != nil {
		return nil, err
	}
	return request, nil
}

func serveIntegrationTCPTarget(conn net.Conn) error {
	request, err := integrationSocksHandshake(conn)
	if err != nil {
		return err
	}
	if request.Command != socksConnect || request.DstAddr.String() != "1.2.3.4:80" {
		return fmt.Errorf("TCP request = %+v", request)
	}
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0x12, 0x34}); err != nil {
		return err
	}
	upload := make([]byte, len("upload"))
	if _, err := io.ReadFull(conn, upload); err != nil {
		return err
	}
	if string(upload) != "upload" {
		return fmt.Errorf("TCP upload = %q", upload)
	}
	_, err = conn.Write([]byte("download"))
	return err
}

func serveIntegrationTCPEchoTarget(conn net.Conn) error {
	request, err := integrationSocksHandshake(conn)
	if err != nil {
		return err
	}
	if request.Command != socksConnect {
		return fmt.Errorf("TCP request command = %d", request.Command)
	}
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0x12, 0x34}); err != nil {
		return err
	}
	payload := make([]byte, 4)
	for {
		if _, err := io.ReadFull(conn, payload); err != nil {
			return err
		}
		if _, err := conn.Write(payload); err != nil {
			return err
		}
	}
}

func serveIntegrationUDPTarget(conn net.Conn) error {
	request, err := integrationSocksHandshake(conn)
	if err != nil {
		return err
	}
	if request.Command != socksUDPAssociate || request.DstAddr.String() != "1.2.3.4:53" {
		return fmt.Errorf("UDP request = %+v", request)
	}
	udpConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer udpConn.Close()
	port := udpConn.LocalAddr().(*net.UDPAddr).Port
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, byte(port >> 8), byte(port)}); err != nil {
		return err
	}
	packet := make([]byte, 512)
	n, sender, err := udpConn.ReadFromUDP(packet)
	if err != nil {
		return err
	}
	want := socksUDPDatagram([4]byte{1, 2, 3, 4}, 53, []byte("ping"))
	if !bytes.Equal(packet[:n], want) {
		return fmt.Errorf("UDP upload = %v, want %v", packet[:n], want)
	}
	_, err = udpConn.WriteToUDP(socksUDPDatagram([4]byte{8, 8, 8, 8}, 53, []byte("pong!!")), sender)
	return err
}

func serveIntegrationUDPEchoTarget(conn net.Conn) error {
	request, err := integrationSocksHandshake(conn)
	if err != nil {
		return err
	}
	if request.Command != socksUDPAssociate {
		return fmt.Errorf("UDP request command = %d", request.Command)
	}
	udpConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer udpConn.Close()
	go func() {
		_, _ = io.Copy(io.Discard, conn)
		_ = udpConn.Close()
	}()
	port := udpConn.LocalAddr().(*net.UDPAddr).Port
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, byte(port >> 8), byte(port)}); err != nil {
		return err
	}
	packet := make([]byte, 512)
	for {
		n, sender, err := udpConn.ReadFromUDP(packet)
		if err != nil {
			return err
		}
		if _, err := udpConn.WriteToUDP(packet[:n], sender); err != nil {
			return err
		}
	}
}

func assertTCPRoundTrip(t *testing.T, conn net.Conn, payload []byte) {
	t.Helper()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("write TCP payload: %v", err)
	}
	response := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, response); err != nil {
		t.Fatalf("read TCP payload: %v", err)
	}
	if !bytes.Equal(response, payload) {
		t.Fatalf("TCP payload = %q, want %q", response, payload)
	}
}

func assertUDPRoundTrip(t *testing.T, packets net.PacketConn, destination net.Addr, payload []byte) {
	t.Helper()
	_ = packets.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := packets.WriteTo(payload, destination); err != nil {
		t.Fatalf("write UDP payload: %v", err)
	}
	response := make([]byte, 64)
	n, _, err := packets.ReadFrom(response)
	if err != nil {
		t.Fatalf("read UDP payload: %v", err)
	}
	if !bytes.Equal(response[:n], payload) {
		t.Fatalf("UDP payload = %q, want %q", response[:n], payload)
	}
}

func assertIntegrationTraffic(t *testing.T, store *TrafficStore, want TrafficDelta) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var got TrafficDelta
	for time.Now().Before(deadline) {
		deltas, _ := store.Collect()
		for _, delta := range deltas {
			got.InboundID, got.Tag, got.Email = delta.InboundID, delta.Tag, delta.Email
			got.Up += delta.Up
			got.Down += delta.Down
		}
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("traffic = %+v, want %+v", got, want)
}
