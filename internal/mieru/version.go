//go:build linux

package mieru

import (
	"fmt"

	mieruversion "github.com/enfein/mieru/v3/pkg/version"
)

const upstreamVersion = "3.36.0"

func verifyRunningUpstreamVersion() error {
	return verifyUpstreamVersion(mieruversion.AppVersion)
}

func verifyUpstreamVersion(version string) error {
	if version != upstreamVersion {
		return fmt.Errorf("Mieru dependency version is %s, require %s", version, upstreamVersion)
	}
	return nil
}
