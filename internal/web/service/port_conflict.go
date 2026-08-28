package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

type transportBits uint8

const (
	transportTCP transportBits = 1 << iota
	transportUDP
)

func inboundTransports(protocol model.Protocol, streamSettings, settings string) transportBits {
	// protocols that ignore streamSettings entirely.
	switch protocol {
	case model.Hysteria, model.WireGuard:
		return transportUDP
	case model.MTProto:
		return transportTCP
	case model.Mieru:
		var parsed mieru.Settings
		if json.Unmarshal([]byte(settings), &parsed) == nil {
			bindings, err := mieru.ExpandBindings(parsed.PortBindings)
			if err == nil {
				var transports transportBits
				for _, binding := range bindings {
					transports |= mieruTransport(binding.Protocol)
				}
				if transports != 0 {
					return transports
				}
			}
		}
		return transportTCP
	}

	var bits transportBits

	// peek at streamSettings.network to spot udp-based transports.
	// parse errors are non-fatal: missing or weird streamSettings just
	// keeps the default tcp bit below.
	network := ""
	if streamSettings != "" {
		var ss map[string]any
		if json.Unmarshal([]byte(streamSettings), &ss) == nil {
			if n, _ := ss["network"].(string); n != "" {
				network = n
			}
		}
	}
	switch network {
	case "kcp", "quic":
		bits |= transportUDP
	default:
		bits |= transportTCP
	}

	// a few protocols carry their L4 choice in settings instead of (or in
	// addition to) streamSettings: SS / Tunnel via a CSV field that wins
	// outright, Mixed via an additive udp boolean.
	if settings != "" {
		var st map[string]any
		if json.Unmarshal([]byte(settings), &st) == nil {
			switch protocol {
			case model.Shadowsocks, model.Tunnel:
				key := "network"
				if protocol == model.Tunnel {
					key = "allowedNetwork"
				}
				if n, ok := st[key].(string); ok && n != "" {
					bits = 0
					for part := range strings.SplitSeq(n, ",") {
						switch strings.TrimSpace(part) {
						case "tcp":
							bits |= transportTCP
						case "udp":
							bits |= transportUDP
						}
					}
				}
			case model.Mixed:
				// socks/http "mixed" inbound: settings.udp=true means it
				// also relays udp on the same port (socks5 udp associate).
				if udpOn, _ := st["udp"].(bool); udpOn {
					bits |= transportUDP
				}
			}
		}
	}

	// safety net: never return zero, even if every parse failed.
	if bits == 0 {
		bits = transportTCP
	}
	return bits
}

func listenOverlaps(a, b string) bool {
	if isAnyListen(a) || isAnyListen(b) {
		return true
	}
	return a == b
}

func isAnyListen(s string) bool {
	return s == "" || s == "0.0.0.0" || s == "::" || s == "::0"
}

type portConflictDetail struct {
	InboundID  int
	Remark     string
	Tag        string
	Listen     string
	Port       int
	Transports transportBits
}

type inboundBinding struct {
	port       int
	transports transportBits
}

func normalizeMieruInbound(inbound *model.Inbound) error {
	if inbound == nil || inbound.Protocol != model.Mieru {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(inbound.Settings), &raw); err != nil {
		return fmt.Errorf("decode mieru settings: %w", err)
	}
	if clients, ok := raw["clients"].([]any); ok {
		for _, value := range clients {
			client, ok := value.(map[string]any)
			if !ok {
				continue
			}
			password, _ := client["password"].(string)
			if password == "" {
				client["password"] = random.Base64URLBytes(24)
			}
		}
	}
	normalized, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	inbound.Settings = string(normalized)
	var settings mieru.Settings
	if err := json.Unmarshal(normalized, &settings); err != nil {
		return fmt.Errorf("decode mieru settings: %w", err)
	}
	bindings, err := mieru.ExpandBindings(settings.PortBindings)
	if err != nil {
		return err
	}
	if len(bindings) == 0 {
		return mieru.ErrInvalidBinding
	}
	inbound.Port = bindings[0].Port
	if _, err := mieru.ParseInbound(inbound); err != nil && !errors.Is(err, mieru.ErrNoUsers) {
		return err
	}
	return nil
}

func inboundBindings(inbound *model.Inbound) ([]inboundBinding, error) {
	if inbound.Protocol != model.Mieru {
		return []inboundBinding{{
			port:       inbound.Port,
			transports: inboundTransports(inbound.Protocol, inbound.StreamSettings, inbound.Settings),
		}}, nil
	}
	var settings mieru.Settings
	if err := json.Unmarshal([]byte(inbound.Settings), &settings); err != nil {
		return nil, fmt.Errorf("decode mieru settings: %w", err)
	}
	expanded, err := mieru.ExpandBindings(settings.PortBindings)
	if err != nil {
		return nil, err
	}
	bindings := make([]inboundBinding, 0, len(expanded))
	for _, binding := range expanded {
		bindings = append(bindings, inboundBinding{port: binding.Port, transports: mieruTransport(binding.Protocol)})
	}
	return bindings, nil
}

func mieruTransport(transport mieru.Transport) transportBits {
	if transport == mieru.TransportUDP {
		return transportUDP
	}
	return transportTCP
}

// String renders the detail as a single-line, user-facing summary.
func (d *portConflictDetail) String() string {
	name := d.Remark
	if name == "" {
		name = d.Tag
	}
	if name == "" {
		name = fmt.Sprintf("#%d", d.InboundID)
	} else if d.InboundID > 0 {
		name = fmt.Sprintf("'%s' (#%d)", name, d.InboundID)
	} else {
		// reserved/system inbounds (e.g. the Xray API) have no DB id.
		name = fmt.Sprintf("'%s'", name)
	}
	listen := d.Listen
	if isAnyListen(listen) {
		listen = "*"
	}
	return fmt.Sprintf("port %d (%s) already used by inbound %s on %s",
		d.Port, transportTagSuffix(d.Transports), name, listen)
}

// defaultXrayAPIPort is the loopback port of the internal Xray API inbound
// (tag "api") seeded into the config template. Used as a fallback when the
// template can't be parsed.
const defaultXrayAPIPort = 62789

// reservedAPIPort returns the port of the internal Xray API inbound declared
// in the config template, falling back to defaultXrayAPIPort.
func reservedAPIPort() int {
	tmpl, err := (&SettingService{}).GetXrayConfigTemplate()
	if err != nil || tmpl == "" {
		return defaultXrayAPIPort
	}
	var parsed struct {
		Inbounds []struct {
			Port int    `json:"port"`
			Tag  string `json:"tag"`
		} `json:"inbounds"`
	}
	if json.Unmarshal([]byte(tmpl), &parsed) != nil {
		return defaultXrayAPIPort
	}
	for _, in := range parsed.Inbounds {
		if in.Tag == "api" && in.Port > 0 {
			return in.Port
		}
	}
	return defaultXrayAPIPort
}

func (s *InboundService) checkPortConflict(inbound *model.Inbound, ignoreId int) (*portConflictDetail, error) {
	newBindings, err := inboundBindings(inbound)
	if err != nil {
		return nil, err
	}

	// The internal Xray API inbound (tag "api", loopback TCP) isn't a DB row,
	// so a local user inbound reusing its port would leave Xray binding the
	// port twice (#5304). Nodes run their own Xray, so this only applies to
	// the local panel.
	if inbound.NodeID == nil && listenOverlaps("127.0.0.1", inbound.Listen) {
		for _, binding := range newBindings {
			if binding.port == reservedAPIPort() && binding.transports&transportTCP != 0 {
				return &portConflictDetail{
					Tag:        "api",
					Listen:     "127.0.0.1",
					Port:       binding.port,
					Transports: transportTCP,
				}, nil
			}
		}
	}

	db := database.GetDB()

	ports := make([]int, 0, len(newBindings))
	for _, binding := range newBindings {
		ports = append(ports, binding.port)
	}
	var candidates []*model.Inbound
	q := db.Model(model.Inbound{}).Where("protocol = ? OR port IN ?", model.Mieru, ports)
	if ignoreId > 0 {
		q = q.Where("id != ?", ignoreId)
	}
	if err := q.Find(&candidates).Error; err != nil {
		return nil, err
	}

	for _, c := range candidates {
		if !sameNode(c.NodeID, inbound.NodeID) {
			continue
		}
		if !listenOverlaps(c.Listen, inbound.Listen) {
			continue
		}
		existingBindings, err := inboundBindings(c)
		if err != nil {
			return nil, err
		}
		for _, existing := range existingBindings {
			for _, candidate := range newBindings {
				if existing.port != candidate.port {
					continue
				}
				shared := existing.transports & candidate.transports
				if shared == 0 {
					continue
				}
				return &portConflictDetail{
					InboundID:  c.Id,
					Remark:     c.Remark,
					Tag:        c.Tag,
					Listen:     c.Listen,
					Port:       candidate.port,
					Transports: shared,
				}, nil
			}
		}
	}
	return nil, nil
}

func sameNode(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func baseInboundTag(port int) string {
	return fmt.Sprintf("in-%v", port)
}

func transportTagSuffix(b transportBits) string {
	switch b {
	case transportTCP:
		return "tcp"
	case transportUDP:
		return "udp"
	case transportTCP | transportUDP:
		return "tcpudp"
	}
	return "any"
}

// nodeTagPrefix scopes a tag to one remote node so the same listen+port
// can live on the central panel and on a node without bumping the global
// UNIQUE(inbounds.tag) constraint. nil → "" (local panel).
func nodeTagPrefix(nodeID *int) string {
	if nodeID == nil {
		return ""
	}
	return fmt.Sprintf("n%d-", *nodeID)
}

func composeInboundTag(port int, nodeID *int, bits transportBits) string {
	return nodeTagPrefix(nodeID) + baseInboundTag(port) + "-" + transportTagSuffix(bits)
}

func isAutoGeneratedTag(tag string, port int, nodeID *int, bits transportBits) bool {
	base := composeInboundTag(port, nodeID, bits)
	if tag == base {
		return true
	}
	suffix, ok := strings.CutPrefix(tag, base+"-")
	if !ok || suffix == "" {
		return false
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s *InboundService) generateInboundTag(inbound *model.Inbound, ignoreId int) (string, error) {
	bits := inboundTransports(inbound.Protocol, inbound.StreamSettings, inbound.Settings)
	candidate := composeInboundTag(inbound.Port, inbound.NodeID, bits)
	exists, err := s.tagExists(candidate, ignoreId)
	if err != nil {
		return "", err
	}
	if !exists {
		return candidate, nil
	}

	for i := 2; i < 100; i++ {
		c := fmt.Sprintf("%s-%d", candidate, i)
		exists, err = s.tagExists(c, ignoreId)
		if err != nil {
			return "", err
		}
		if !exists {
			return c, nil
		}
	}
	return "", common.NewError("could not pick a unique inbound tag for port:", inbound.Port)
}

func (s *InboundService) resolveInboundTag(inbound *model.Inbound, ignoreId int) (string, error) {
	if inbound.Tag != "" {
		taken, err := s.tagExists(inbound.Tag, ignoreId)
		if err != nil {
			return "", err
		}
		if !taken {
			return inbound.Tag, nil
		}
	}
	return s.generateInboundTag(inbound, ignoreId)
}

func (s *InboundService) tagExists(tag string, ignoreId int) (bool, error) {
	db := database.GetDB()
	q := db.Model(model.Inbound{}).Where("tag = ?", tag)
	if ignoreId > 0 {
		q = q.Where("id != ?", ignoreId)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
