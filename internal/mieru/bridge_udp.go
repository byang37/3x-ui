package mieru

import (
	"bytes"
	"fmt"
	"net"
	"time"

	apicommon "github.com/enfein/mieru/v3/apis/common"
	mierumodel "github.com/enfein/mieru/v3/apis/model"
)

func bridgeUDP(client, downstream net.Conn, counter *SessionCounter) error {
	response, err := mierumodel.ReadSocks5Response(downstream)
	if err != nil {
		return fmt.Errorf("read xray UDP associate response: %w", err)
	}
	if _, err := client.Write(response.Raw); err != nil {
		return fmt.Errorf("write Mieru UDP associate response: %w", err)
	}
	if response.Reply != 0 {
		return fmt.Errorf("xray UDP associate failed with reply %d", response.Reply)
	}
	destination, err := udpDestination(downstream, response)
	if err != nil {
		return err
	}
	udpConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return fmt.Errorf("open Mieru UDP bridge: %w", err)
	}
	defer udpConn.Close()

	tunnel := apicommon.NewPacketOverStreamTunnel(client)
	errorsCh := make(chan error, 2)
	go func() {
		buf := make([]byte, 1<<16)
		for {
			n, err := tunnel.Read(buf)
			if err != nil {
				errorsCh <- err
				return
			}
			payload, target, targetType, err := parseSocksUDPDatagram(buf[:n])
			if err != nil {
				errorsCh <- err
				return
			}
			if _, err := udpConn.WriteToUDP(buf[:n], destination); err != nil {
				errorsCh <- err
				return
			}
			counter.AddUpload(int64(payload))
			counter.ObserveDestination(target, targetType, time.Now())
		}
	}()
	go func() {
		buf := make([]byte, 1<<16)
		for {
			n, _, err := udpConn.ReadFromUDP(buf)
			if err != nil {
				errorsCh <- err
				return
			}
			payload, err := socksUDPPayloadLen(buf[:n])
			if err != nil {
				errorsCh <- err
				return
			}
			if _, err := tunnel.Write(buf[:n]); err != nil {
				errorsCh <- err
				return
			}
			counter.AddDownload(int64(payload))
		}
	}()

	first := <-errorsCh
	_ = tunnel.Close()
	_ = udpConn.Close()
	_ = downstream.Close()
	second := <-errorsCh
	if isExpectedClose(first) && isExpectedClose(second) {
		return nil
	}
	if !isExpectedClose(first) {
		return first
	}
	return second
}

func udpDestination(conn net.Conn, response *mierumodel.Response) (*net.UDPAddr, error) {
	port := response.BindAddr.Port
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("xray UDP bind port %d is invalid", port)
	}
	ip := response.BindAddr.IP
	if ip == nil || ip.IsUnspecified() {
		remote, ok := conn.RemoteAddr().(*net.TCPAddr)
		if !ok {
			return nil, fmt.Errorf("xray SOCKS remote address has type %T", conn.RemoteAddr())
		}
		ip = remote.IP
	}
	if ip == nil || ip.IsUnspecified() {
		return nil, fmt.Errorf("xray UDP bind address is unspecified")
	}
	return &net.UDPAddr{IP: ip, Port: port}, nil
}

func socksUDPPayloadLen(packet []byte) (int, error) {
	payload, _, _, err := parseSocksUDPDatagram(packet)
	return payload, err
}

func parseSocksUDPDatagram(packet []byte) (int, string, string, error) {
	if len(packet) < 4 || packet[0] != 0 || packet[1] != 0 || packet[2] != 0 {
		return 0, "", "", fmt.Errorf("invalid SOCKS UDP datagram")
	}
	reader := bytes.NewReader(packet[3:])
	var address mierumodel.AddrSpec
	if err := address.ReadFromSocks5(reader); err != nil {
		return 0, "", "", fmt.Errorf("parse SOCKS UDP address: %w", err)
	}
	target, targetType, err := normalizeSocksDestination(address)
	if err != nil {
		return 0, "", "", err
	}
	return reader.Len(), target, targetType, nil
}
