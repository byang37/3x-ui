package mieru

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-json"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"github.com/enfein/mieru/v3/apis/server"
	"github.com/enfein/mieru/v3/apis/trafficpattern"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"
)

var (
	ErrInvalidBinding        = errors.New("invalid mieru port binding")
	ErrInvalidTrafficPattern = errors.New("invalid mieru traffic pattern")
	ErrInvalidUser           = errors.New("invalid mieru user")
	ErrNoUsers               = errors.New("mieru inbound has no enabled users")
)

type Transport string

const (
	TransportTCP Transport = "TCP"
	TransportUDP Transport = "UDP"
)

type PortBinding struct {
	Port      int       `json:"port,omitempty"`
	PortRange string    `json:"portRange,omitempty"`
	Protocol  Transport `json:"protocol"`
}

type BoundPort struct {
	Port     int
	Protocol Transport
}

type User struct {
	Name     string
	Password string
}

type Settings struct {
	Clients             []model.Client `json:"clients"`
	PortBindings        []PortBinding  `json:"portBindings"`
	MTU                 int            `json:"mtu,omitempty"`
	TrafficPattern      string         `json:"trafficPattern,omitempty"`
	UserHintIsMandatory bool           `json:"userHintIsMandatory,omitempty"`
}

type InstanceConfig struct {
	ID                  int
	Tag                 string
	Listen              string
	PortBindings        []PortBinding
	MTU                 int
	TrafficPattern      string
	UserHintIsMandatory bool
	Users               []User
}

func ParseInbound(inbound *model.Inbound) (InstanceConfig, error) {
	if inbound == nil || inbound.Protocol != model.Mieru {
		return InstanceConfig{}, fmt.Errorf("mieru config requires a mieru inbound")
	}
	var settings Settings
	if err := json.Unmarshal([]byte(inbound.Settings), &settings); err != nil {
		return InstanceConfig{}, fmt.Errorf("decode mieru settings: %w", err)
	}
	if _, err := ExpandBindings(settings.PortBindings); err != nil {
		return InstanceConfig{}, err
	}
	if settings.MTU != 0 && (settings.MTU < 1280 || settings.MTU > 1500) {
		return InstanceConfig{}, fmt.Errorf("mieru MTU %d is outside [1280, 1500]", settings.MTU)
	}
	if settings.TrafficPattern != "" {
		if _, err := trafficpattern.Decode(settings.TrafficPattern); err != nil {
			return InstanceConfig{}, fmt.Errorf("%w: %v", ErrInvalidTrafficPattern, err)
		}
	}

	users := make([]User, 0, len(settings.Clients))
	seen := make(map[string]struct{}, len(settings.Clients))
	for _, client := range settings.Clients {
		if !client.Enable {
			continue
		}
		if err := validateUser(client.Email, client.Password); err != nil {
			return InstanceConfig{}, err
		}
		if _, ok := seen[client.Email]; ok {
			return InstanceConfig{}, fmt.Errorf("%w: duplicate username %q", ErrInvalidUser, client.Email)
		}
		seen[client.Email] = struct{}{}
		users = append(users, User{Name: client.Email, Password: client.Password})
	}
	if len(users) == 0 {
		return InstanceConfig{}, ErrNoUsers
	}

	return InstanceConfig{
		ID:                  inbound.Id,
		Tag:                 inbound.Tag,
		Listen:              inbound.Listen,
		PortBindings:        settings.PortBindings,
		MTU:                 settings.MTU,
		TrafficPattern:      settings.TrafficPattern,
		UserHintIsMandatory: settings.UserHintIsMandatory,
		Users:               users,
	}, nil
}

func validateUser(name, password string) error {
	if len(name) < 1 || len(name) > 64 {
		return fmt.Errorf("%w: username must contain 1 through 64 bytes", ErrInvalidUser)
	}
	if len(password) < 1 || len(password) > 64 {
		return fmt.Errorf("%w: password must contain 1 through 64 bytes", ErrInvalidUser)
	}
	return nil
}

func ExpandBindings(bindings []PortBinding) ([]BoundPort, error) {
	if len(bindings) == 0 {
		return nil, fmt.Errorf("%w: at least one binding is required", ErrInvalidBinding)
	}
	result := make([]BoundPort, 0, len(bindings))
	seen := make(map[BoundPort]struct{})
	for _, binding := range bindings {
		if binding.Protocol != TransportTCP && binding.Protocol != TransportUDP {
			return nil, fmt.Errorf("%w: unsupported transport %q", ErrInvalidBinding, binding.Protocol)
		}
		if (binding.Port != 0) == (binding.PortRange != "") {
			return nil, fmt.Errorf("%w: set exactly one of port or portRange", ErrInvalidBinding)
		}
		first, last := binding.Port, binding.Port
		if binding.PortRange != "" {
			var err error
			first, last, err = parsePortRange(binding.PortRange)
			if err != nil {
				return nil, err
			}
		}
		if first < 1 || last > 65535 || first > last {
			return nil, fmt.Errorf("%w: port interval %d-%d is outside 1-65535", ErrInvalidBinding, first, last)
		}
		for port := first; port <= last; port++ {
			bound := BoundPort{Port: port, Protocol: binding.Protocol}
			if _, ok := seen[bound]; ok {
				return nil, fmt.Errorf("%w: duplicate %s port %d", ErrInvalidBinding, binding.Protocol, port)
			}
			seen[bound] = struct{}{}
			result = append(result, bound)
		}
	}
	return result, nil
}

func parsePortRange(value string) (int, int, error) {
	firstText, lastText, ok := strings.Cut(value, "-")
	if !ok || strings.Contains(lastText, "-") {
		return 0, 0, fmt.Errorf("%w: invalid port range %q", ErrInvalidBinding, value)
	}
	first, err := strconv.Atoi(firstText)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: invalid port range %q", ErrInvalidBinding, value)
	}
	last, err := strconv.Atoi(lastText)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: invalid port range %q", ErrInvalidBinding, value)
	}
	return first, last, nil
}

func buildServerConfig(config InstanceConfig) (*server.ServerConfig, error) {
	bindings := make([]*appctlpb.PortBinding, 0, len(config.PortBindings))
	for _, binding := range config.PortBindings {
		protocol := appctlpb.TransportProtocol_TCP
		if binding.Protocol == TransportUDP {
			protocol = appctlpb.TransportProtocol_UDP
		}
		pbBinding := &appctlpb.PortBinding{Protocol: protocol.Enum()}
		if binding.PortRange != "" {
			pbBinding.PortRange = proto.String(binding.PortRange)
		} else {
			pbBinding.Port = proto.Int32(int32(binding.Port))
		}
		bindings = append(bindings, pbBinding)
	}
	users := make([]*appctlpb.User, 0, len(config.Users))
	for _, user := range config.Users {
		users = append(users, &appctlpb.User{Name: proto.String(user.Name), Password: proto.String(user.Password)})
	}
	serverConfig := &appctlpb.ServerConfig{
		PortBindings: bindings,
		Users:        users,
		AdvancedSettings: &appctlpb.ServerAdvancedSettings{
			UserHintIsMandatory: proto.Bool(config.UserHintIsMandatory),
		},
	}
	if config.MTU != 0 {
		serverConfig.Mtu = proto.Int32(int32(config.MTU))
	}
	if config.TrafficPattern != "" {
		pattern, err := trafficpattern.Decode(config.TrafficPattern)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidTrafficPattern, err)
		}
		serverConfig.TrafficPattern = pattern
	}
	return &server.ServerConfig{Config: serverConfig}, nil
}
