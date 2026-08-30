package mieru

import (
	"fmt"
	"net"
	"strings"

	"github.com/enfein/mieru/v3/apis/trafficpattern"
	"github.com/enfein/mieru/v3/pkg/appctl"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"github.com/enfein/mieru/v3/pkg/common"
	"google.golang.org/protobuf/proto"
)

type ShareConfig struct {
	Username       string
	Password       string
	Address        string
	ProfileName    string
	PortBindings   []PortBinding
	MTU            int
	TrafficPattern string
}

func BuildShareLinks(config ShareConfig) ([]string, error) {
	profile, err := buildClientProfile(config)
	if err != nil {
		return nil, err
	}
	return appctl.ClientProfileToMultiURLs(profile)
}

// BuildClientConfigJSON renders profiles as a complete configuration accepted
// by the official mieru client on a fresh installation.
func BuildClientConfigJSON(configs []ShareConfig) ([]byte, error) {
	if len(configs) == 0 {
		return nil, fmt.Errorf("mieru client config has no profiles")
	}
	profiles := make([]*appctlpb.ClientProfile, 0, len(configs))
	seenNames := make(map[string]struct{}, len(configs))
	for _, config := range configs {
		profile, err := buildClientProfile(config)
		if err != nil {
			return nil, err
		}
		name := profile.GetProfileName()
		if _, exists := seenNames[name]; exists {
			return nil, fmt.Errorf("duplicate mieru profile name %q", name)
		}
		seenNames[name] = struct{}{}
		profiles = append(profiles, profile)
	}

	clientConfig := &appctlpb.ClientConfig{
		Profiles:        profiles,
		ActiveProfile:   proto.String(profiles[0].GetProfileName()),
		RpcPort:         proto.Int32(0),
		Socks5Port:      proto.Int32(1080),
		LoggingLevel:    appctlpb.LoggingLevel_INFO.Enum(),
		Socks5ListenLAN: proto.Bool(false),
	}
	if err := appctl.ValidateFullClientConfig(clientConfig); err != nil {
		return nil, fmt.Errorf("validate mieru client config: %w", err)
	}
	return common.MarshalJSON(clientConfig)
}

func buildClientProfile(config ShareConfig) (*appctlpb.ClientProfile, error) {
	if err := validateUser(config.Username, config.Password); err != nil {
		return nil, err
	}
	address := strings.Trim(config.Address, "[]")
	if address == "" {
		return nil, fmt.Errorf("mieru share address is empty")
	}
	if _, err := ExpandBindings(config.PortBindings); err != nil {
		return nil, err
	}
	profileName := config.ProfileName
	if profileName == "" {
		profileName = config.Username
	}
	profile := &appctlpb.ClientProfile{
		ProfileName: proto.String(profileName),
		User: &appctlpb.User{
			Name:     proto.String(config.Username),
			Password: proto.String(config.Password),
		},
	}
	if config.MTU != 0 {
		if config.MTU < 1280 || config.MTU > 1500 {
			return nil, fmt.Errorf("mieru MTU %d is outside [1280, 1500]", config.MTU)
		}
		profile.Mtu = proto.Int32(int32(config.MTU))
	}
	if config.TrafficPattern != "" {
		pattern, err := trafficpattern.Decode(config.TrafficPattern)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidTrafficPattern, err)
		}
		profile.TrafficPattern = pattern
	}
	server := &appctlpb.ServerEndpoint{}
	if net.ParseIP(address) != nil {
		server.IpAddress = proto.String(address)
	} else {
		server.DomainName = proto.String(address)
	}
	for _, binding := range config.PortBindings {
		protocol := appctlpb.TransportProtocol(appctlpb.TransportProtocol_value[string(binding.Protocol)])
		pbBinding := &appctlpb.PortBinding{Protocol: protocol.Enum()}
		if binding.PortRange != "" {
			pbBinding.PortRange = proto.String(binding.PortRange)
		} else {
			pbBinding.Port = proto.Int32(int32(binding.Port))
		}
		server.PortBindings = append(server.PortBindings, pbBinding)
	}
	profile.Servers = []*appctlpb.ServerEndpoint{server}
	return profile, nil
}
