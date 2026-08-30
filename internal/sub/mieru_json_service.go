package sub

import (
	"fmt"
	"strings"

	"github.com/goccy/go-json"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
)

// MieruJSONService renders complete configurations for the official mieru
// client. It is deliberately separate from SubJsonService, whose output is an
// Xray configuration with a different top-level schema.
type MieruJSONService struct {
	SubService *SubService
}

func NewMieruJSONService(subService *SubService) *MieruJSONService {
	return &MieruJSONService{SubService: subService}
}

func (s *MieruJSONService) GetJSON(subID, host string) (string, string, error) {
	subReq := s.SubService.ForRequest(host)
	subReq.subscriptionBody = true
	inbounds, err := subReq.getInboundsBySubId(subID)
	if err != nil {
		return "", "", err
	}

	configs := make([]mieru.ShareConfig, 0)
	emails := make(map[string]struct{})
	profileNames := make(map[string]int)
	for _, inbound := range inbounds {
		if inbound.Protocol != model.Mieru {
			continue
		}
		var settings mieru.Settings
		if err := json.Unmarshal([]byte(inbound.Settings), &settings); err != nil {
			return "", "", fmt.Errorf("decode Mieru inbound %d settings: %w", inbound.Id, err)
		}
		for _, client := range subReq.matchingClients(inbound, subID) {
			if !client.Enable {
				continue
			}
			profileName := subReq.genRemark(inbound, client.Email, "", "")
			if profileName == "" {
				profileName = inbound.Remark
			}
			if profileName == "" {
				profileName = client.Email
			}
			profileName = uniqueMieruProfileName(profileName, profileNames)
			configs = append(configs, mieru.ShareConfig{
				Username:       client.Email,
				Password:       client.Password,
				Address:        subReq.resolveInboundAddress(inbound),
				ProfileName:    profileName,
				PortBindings:   settings.PortBindings,
				MTU:            settings.MTU,
				TrafficPattern: settings.TrafficPattern,
			})
			emails[client.Email] = struct{}{}
		}
	}
	if len(configs) == 0 {
		return "", "", nil
	}

	raw, err := mieru.BuildClientConfigJSON(configs)
	if err != nil {
		return "", "", err
	}
	emailList := make([]string, 0, len(emails))
	for email := range emails {
		emailList = append(emailList, email)
	}
	traffic, _ := subReq.AggregateTrafficByEmails(emailList)
	header := fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", traffic.Up, traffic.Down, traffic.Total, traffic.ExpiryTime/1000)
	return string(raw), header, nil
}

func uniqueMieruProfileName(name string, used map[string]int) string {
	name = strings.TrimSpace(name)
	used[name]++
	if used[name] == 1 {
		return name
	}
	return fmt.Sprintf("%s (%d)", name, used[name])
}
