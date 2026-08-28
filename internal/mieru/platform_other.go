//go:build !linux

package mieru

import (
	"fmt"
	"runtime"
)

func platformServerFactory(InstanceConfig) (runtimeServer, error) {
	return nil, fmt.Errorf("%w; current platform is %s, remote Linux nodes remain supported", ErrUnsupportedPlatform, runtime.GOOS)
}
