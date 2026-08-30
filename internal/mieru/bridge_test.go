package mieru

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	apicommon "github.com/enfein/mieru/v3/apis/common"
)

func TestBridgeTCPCountsOnlyPayload(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	credential := BridgeCredential{Username: "alice", Password: "bridge-secret"}
	serverErr := make(chan error, 1)
	go func() { serverErr <- serveFakeTCPSocks(listener, credential) }()

	proxySide, clientSide := net.Pipe()
	t.Cleanup(func() {
		_ = proxySide.Close()
		_ = clientSide.Close()
	})
	store := NewTrafficStore()
	session := store.Begin(7, "cm-entry", "alice", proxySide)
	t.Cleanup(session.Close)
	bridgeErr := make(chan error, 1)
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	request := ProxyRequest{Command: socksConnect, Raw: []byte{5, 1, 0, 1, 1, 2, 3, 4, 0, 80}}
	go func() {
		bridgeErr <- bridgeRequest(context.Background(), endpoint, credential, proxySide, request, session)
	}()

	response := make([]byte, 10)
	if _, err := io.ReadFull(clientSide, response); err != nil {
		t.Fatalf("read SOCKS response: %v", err)
	}
	if !bytes.Equal(response, []byte{5, 0, 0, 1, 127, 0, 0, 1, 0x12, 0x34}) {
		t.Fatalf("SOCKS response = %v", response)
	}
	if _, err := clientSide.Write([]byte("upload")); err != nil {
		t.Fatalf("write upload: %v", err)
	}
	download := make([]byte, len("download"))
	if _, err := io.ReadFull(clientSide, download); err != nil {
		t.Fatalf("read download: %v", err)
	}
	if string(download) != "download" {
		t.Fatalf("download = %q", download)
	}
	_ = clientSide.Close()

	select {
	case err := <-bridgeErr:
		if err != nil {
			t.Fatalf("bridgeRequest: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("bridgeRequest did not stop")
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("fake SOCKS server: %v", err)
	}
	deltas, _ := store.Collect()
	want := TrafficDelta{InboundID: 7, Tag: "cm-entry", Email: "alice", Up: 6, Down: 8}
	if len(deltas) != 1 || deltas[0] != want {
		t.Fatalf("deltas = %#v, want %#v", deltas, want)
	}
	destinations := store.CollectDestinations()
	if len(destinations) != 1 || destinations[0].Target != "1.2.3.4" || destinations[0].TargetType != DestinationTypeIP {
		t.Fatalf("destinations = %#v, want TCP target 1.2.3.4", destinations)
	}
}

func TestDestinationFromSocksRequestNormalizesAndValidatesDomain(t *testing.T) {
	domainRequest := func(domain string) []byte {
		raw := []byte{5, 1, 0, 3, byte(len(domain))}
		raw = append(raw, domain...)
		return append(raw, 1, 187)
	}

	target, targetType, err := destinationFromSocksRequest(domainRequest("Example.COM."))
	if err != nil || target != "example.com" || targetType != DestinationTypeDomain {
		t.Fatalf("normalized domain = %q/%q err=%v", target, targetType, err)
	}
	if _, _, err := destinationFromSocksRequest(domainRequest("bad/name")); err == nil {
		t.Fatal("invalid SOCKS domain was accepted")
	}
}

func serveFakeTCPSocks(listener net.Listener, credential BridgeCredential) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	auth := make([]byte, 3)
	if _, err := io.ReadFull(conn, auth); err != nil {
		return err
	}
	if !bytes.Equal(auth, []byte{5, 1, 2}) {
		return fmt.Errorf("auth request = %v", auth)
	}
	if _, err := conn.Write([]byte{5, 2}); err != nil {
		return err
	}
	if err := readFakePasswordAuth(conn, credential.Username, credential.Password); err != nil {
		return err
	}
	request := make([]byte, 10)
	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}
	if !bytes.Equal(request, []byte{5, 1, 0, 1, 1, 2, 3, 4, 0, 80}) {
		return fmt.Errorf("connection request = %v", request)
	}
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0x12, 0x34}); err != nil {
		return err
	}
	upload := make([]byte, len("upload"))
	if _, err := io.ReadFull(conn, upload); err != nil {
		return err
	}
	if string(upload) != "upload" {
		return fmt.Errorf("upload = %q", upload)
	}
	_, err = conn.Write([]byte("download"))
	return err
}

func TestBridgeUDPCountsOnlyDatagramPayload(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	credential := BridgeCredential{Username: "alice", Password: "bridge-secret"}
	serverErr := make(chan error, 1)
	go func() { serverErr <- serveFakeUDPSocks(listener, credential) }()

	proxySide, clientSide := net.Pipe()
	t.Cleanup(func() {
		_ = proxySide.Close()
		_ = clientSide.Close()
	})
	_ = clientSide.SetDeadline(time.Now().Add(3 * time.Second))
	store := NewTrafficStore()
	session := store.Begin(8, "cm-udp", "alice", proxySide)
	t.Cleanup(session.Close)
	bridgeErr := make(chan error, 1)
	endpoint := BridgeEndpoint{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	request := ProxyRequest{Command: socksUDPAssociate, Raw: []byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}}
	go func() {
		bridgeErr <- bridgeRequest(context.Background(), endpoint, credential, proxySide, request, session)
	}()

	response := make([]byte, 10)
	if _, err := io.ReadFull(clientSide, response); err != nil {
		t.Fatalf("read UDP associate response: %v", err)
	}
	tunnel := apicommon.NewPacketOverStreamTunnel(clientSide)
	upload := socksUDPDatagram([4]byte{1, 2, 3, 4}, 53, []byte("ping"))
	if _, err := tunnel.Write(upload); err != nil {
		t.Fatalf("write packet tunnel: %v", err)
	}
	download := make([]byte, 512)
	n, err := tunnel.Read(download)
	if err != nil {
		t.Fatalf("read packet tunnel: %v", err)
	}
	wantDownload := socksUDPDatagram([4]byte{8, 8, 8, 8}, 53, []byte("pong!!"))
	if !bytes.Equal(download[:n], wantDownload) {
		t.Fatalf("UDP download = %v, want %v", download[:n], wantDownload)
	}
	_ = clientSide.Close()

	select {
	case err := <-bridgeErr:
		if err != nil {
			t.Fatalf("bridgeRequest: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("UDP bridge did not stop")
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("fake UDP SOCKS server: %v", err)
	}
	deltas, _ := store.Collect()
	want := TrafficDelta{InboundID: 8, Tag: "cm-udp", Email: "alice", Up: 4, Down: 6}
	if len(deltas) != 1 || deltas[0] != want {
		t.Fatalf("deltas = %#v, want %#v", deltas, want)
	}
	destinations := store.CollectDestinations()
	if len(destinations) != 1 || destinations[0].Target != "1.2.3.4" || destinations[0].TargetType != DestinationTypeIP {
		t.Fatalf("destinations = %#v, want UDP target 1.2.3.4", destinations)
	}
}

func serveFakeUDPSocks(listener net.Listener, credential BridgeCredential) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	auth := make([]byte, 3)
	if _, err := io.ReadFull(conn, auth); err != nil {
		return err
	}
	if !bytes.Equal(auth, []byte{5, 1, 2}) {
		return fmt.Errorf("auth request = %v", auth)
	}
	if _, err := conn.Write([]byte{5, 2}); err != nil {
		return err
	}
	if err := readFakePasswordAuth(conn, credential.Username, credential.Password); err != nil {
		return err
	}
	request := make([]byte, 10)
	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}
	if !bytes.Equal(request, []byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}) {
		return fmt.Errorf("UDP request = %v", request)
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
	buf := make([]byte, 512)
	n, sender, err := udpConn.ReadFromUDP(buf)
	if err != nil {
		return err
	}
	wantUpload := socksUDPDatagram([4]byte{1, 2, 3, 4}, 53, []byte("ping"))
	if !bytes.Equal(buf[:n], wantUpload) {
		return fmt.Errorf("UDP upload = %v, want %v", buf[:n], wantUpload)
	}
	_, err = udpConn.WriteToUDP(socksUDPDatagram([4]byte{8, 8, 8, 8}, 53, []byte("pong!!")), sender)
	return err
}

func readFakePasswordAuth(conn net.Conn, username, password string) error {
	request := make([]byte, 3+len(username)+len(password))
	if _, err := io.ReadFull(conn, request); err != nil {
		return err
	}
	want := []byte{1, byte(len(username))}
	want = append(want, username...)
	want = append(want, byte(len(password)))
	want = append(want, password...)
	if !bytes.Equal(request, want) {
		return fmt.Errorf("password auth request = %v, want %v", request, want)
	}
	_, err := conn.Write([]byte{1, 0})
	return err
}

func socksUDPDatagram(ip [4]byte, port int, payload []byte) []byte {
	packet := []byte{0, 0, 0, 1, ip[0], ip[1], ip[2], ip[3], byte(port >> 8), byte(port)}
	return append(packet, payload...)
}
