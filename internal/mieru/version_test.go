//go:build linux

package mieru

import (
	"testing"

	mieruversion "github.com/enfein/mieru/v3/pkg/version"
)

func TestVerifyUpstreamVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		wantErr bool
	}{
		{
			name:    "pinned version",
			version: upstreamVersion,
		},
		{
			name:    "upgraded version",
			version: "3.37.0",
			wantErr: true,
		},
		{
			name:    "version missing",
			version: "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifyUpstreamVersion(tt.version)
			if (err != nil) != tt.wantErr {
				t.Fatalf("verifyUpstreamVersion() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDependencyReportsPinnedUpstreamVersion(t *testing.T) {
	if err := verifyUpstreamVersion(mieruversion.AppVersion); err != nil {
		t.Fatal(err)
	}
}
