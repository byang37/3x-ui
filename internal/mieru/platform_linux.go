//go:build linux

package mieru

func platformServerFactory(config InstanceConfig) (runtimeServer, error) {
	return newOfficialRuntimeServer(config)
}
