package service

import (
	"net"
	"strings"
	"time"
	"unicode"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const maxDestinationTargetLength = 253

type DestinationObservation struct {
	At         time.Time
	Email      string
	InboundTag string
	Target     string
	TargetType string
}

func parseDestinationObservation(line string) (DestinationObservation, bool) {
	if !containsAccessLogToken(line, "accepted") {
		return DestinationObservation{}, false
	}

	entry := parseAccessLogFields(line)
	if entry.DateTime.IsZero() || entry.Email == "" || entry.Inbound == "" ||
		(entry.Inbound == "api" && entry.Outbound == "api") {
		return DestinationObservation{}, false
	}

	target, targetType, ok := normalizeDestination(entry.ToAddress)
	if !ok {
		return DestinationObservation{}, false
	}
	return DestinationObservation{
		At:         entry.DateTime,
		Email:      entry.Email,
		InboundTag: entry.Inbound,
		Target:     target,
		TargetType: targetType,
	}, true
}

func containsAccessLogToken(line, token string) bool {
	for _, field := range strings.Fields(line) {
		if field == token {
			return true
		}
	}
	return false
}

func normalizeDestination(raw string) (target, targetType string, ok bool) {
	network, endpoint, found := strings.Cut(raw, ":")
	if !found || (network != "tcp" && network != "udp") {
		return "", "", false
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || port == "" || host == "" {
		return "", "", false
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > maxDestinationTargetLength {
		return "", "", false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), model.DestinationTypeIP, true
	}

	host = strings.ToLower(host)
	if !validDestinationDomain(host) {
		return "", "", false
	}
	return host, model.DestinationTypeDomain, true
}

func validDestinationDomain(host string) bool {
	if len(host) == 0 || len(host) > maxDestinationTargetLength {
		return false
	}
	for _, r := range host {
		if r > unicode.MaxASCII || unicode.IsControl(r) {
			return false
		}
	}
	for _, label := range strings.Split(host, ".") {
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
