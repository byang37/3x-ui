//go:build linux

package mieru

func platformServerFactory(config InstanceConfig) (runtimeServer, error) {
	if err := verifyRunningUpstreamVersion(); err != nil {
		return nil, err
	}
	return newOfficialRuntimeServer(config)
}
