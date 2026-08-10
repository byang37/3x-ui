package service

import (
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestParseDestinationObservation(t *testing.T) {
	tests := []struct {
		name        string
		line        string
		target      string
		targetType  string
		email       string
		inboundTag  string
		shouldParse bool
	}{
		{
			name:        "domain is normalized",
			line:        "2026/08/10 10:00:00.000000 from 1.2.3.4:1 accepted tcp:WWW.Example.COM.:443 [in-a >> direct] email: alice",
			target:      "www.example.com",
			targetType:  model.DestinationTypeDomain,
			email:       "alice",
			inboundTag:  "in-a",
			shouldParse: true,
		},
		{
			name:        "ipv4 falls back to ip",
			line:        "2026/08/10 10:00:00.000000 from 1.2.3.4:1 accepted udp:203.0.113.7:53 [in-a >> direct] email: alice",
			target:      "203.0.113.7",
			targetType:  model.DestinationTypeIP,
			email:       "alice",
			inboundTag:  "in-a",
			shouldParse: true,
		},
		{
			name:        "ipv6 brackets are removed",
			line:        "2026/08/10 10:00:00.000000 from [::1]:1 accepted tcp:[2001:db8::8]:443 [in-v6 >> direct] email: alice",
			target:      "2001:db8::8",
			targetType:  model.DestinationTypeIP,
			email:       "alice",
			inboundTag:  "in-v6",
			shouldParse: true,
		},
		{
			name:        "rejected connection is ignored",
			line:        "2026/08/10 10:00:00.000000 from 1.2.3.4:1 rejected proxy/http: invalid request",
			shouldParse: false,
		},
		{
			name:        "api traffic is ignored",
			line:        "2026/08/10 10:00:00.000000 from tcp:127.0.0.1:1 accepted tcp:127.0.0.1:2 [api >> api] email: panel-api",
			shouldParse: false,
		},
		{
			name:        "missing email is ignored",
			line:        "2026/08/10 10:00:00.000000 from 1.2.3.4:1 accepted tcp:example.com:443 [in-a >> direct]",
			shouldParse: false,
		},
		{
			name:        "missing inbound is ignored",
			line:        "2026/08/10 10:00:00.000000 from 1.2.3.4:1 accepted tcp:example.com:443 email: alice",
			shouldParse: false,
		},
		{
			name:        "url path is not stored as a host",
			line:        "2026/08/10 10:00:00.000000 from 1.2.3.4:1 accepted tcp:example.com/path:443 [in-a >> direct] email: alice",
			shouldParse: false,
		},
		{
			name:        "malformed input is ignored",
			line:        "attacker controlled text",
			shouldParse: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			observation, ok := parseDestinationObservation(test.line)
			if ok != test.shouldParse {
				t.Fatalf("parse result = %v, want %v; observation=%+v", ok, test.shouldParse, observation)
			}
			if !ok {
				return
			}
			if observation.At.IsZero() {
				t.Fatal("parsed timestamp is zero")
			}
			if observation.Target != test.target || observation.TargetType != test.targetType ||
				observation.Email != test.email || observation.InboundTag != test.inboundTag {
				t.Fatalf("observation = %+v", observation)
			}
		})
	}
}

func TestNormalizeDestinationRejectsUnsafeHosts(t *testing.T) {
	unsafe := []string{
		"tcp:bad host:443",
		"tcp:-bad.example:443",
		"tcp:bad-.example:443",
		"tcp:example..com:443",
		"tcp:example.com?secret=1:443",
		"tcp:example.com\x00:443",
		"tcp:" + strings.Repeat("a", 254) + ":443",
	}
	for _, raw := range unsafe {
		if target, kind, ok := normalizeDestination(raw); ok {
			t.Errorf("normalizeDestination(%q) = (%q, %q, true), want rejection", raw, target, kind)
		}
	}
}
