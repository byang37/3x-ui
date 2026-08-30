package mieru

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"sync/atomic"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

type instance struct {
	config   InstanceConfig
	endpoint BridgeEndpoint
	server   runtimeServer
	traffic  *TrafficStore
	stopping atomic.Bool
}

func startInstance(config InstanceConfig, endpoint BridgeEndpoint, server runtimeServer, traffic *TrafficStore) (*instance, error) {
	if err := server.Start(); err != nil {
		return nil, err
	}
	inst := &instance{config: config, endpoint: endpoint, server: server, traffic: traffic}
	go inst.acceptLoop()
	return inst, nil
}

func (i *instance) acceptLoop() {
	for {
		accepted, err := i.server.Accept()
		if err != nil {
			if i.stopping.Load() {
				if !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
					logger.Warningf("Mieru inbound ID %d (%s) accept loop at bridge endpoint %s: %v", i.config.ID, i.config.Tag, i.bridgeEndpoint(), err)
				}
				return
			}
			logger.Warningf("Mieru inbound ID %d (%s) rejected connection at bridge endpoint %s: %v", i.config.ID, i.config.Tag, i.bridgeEndpoint(), err)
			continue
		}
		session := i.traffic.Begin(i.config.ID, i.config.Tag, accepted.User, accepted.Conn)
		credential, ok := i.bridgeCredential(accepted.User)
		if !ok {
			logger.Warningf("Mieru inbound ID %d (%s) accepted unknown user %q for bridge endpoint %s", i.config.ID, i.config.Tag, accepted.User, i.bridgeEndpoint())
			session.Close()
			_ = accepted.Conn.Close()
			continue
		}
		go func() {
			defer session.Close()
			defer accepted.Conn.Close()
			if err := bridgeRequest(context.Background(), i.endpoint, credential, accepted.Conn, accepted.Request, session); err != nil {
				logger.Warningf("Mieru inbound ID %d (%s) bridge request for user %q to endpoint %s: %v", i.config.ID, i.config.Tag, accepted.User, i.bridgeEndpoint(), err)
			}
		}()
	}
}

func (i *instance) bridgeEndpoint() string {
	return net.JoinHostPort(i.endpoint.Host, strconv.Itoa(i.endpoint.Port))
}

func (i *instance) bridgeCredential(name string) (BridgeCredential, bool) {
	for _, user := range i.config.Users {
		if user.Name == name {
			return BridgeCredentialFor(i.config.ID, user), true
		}
	}
	return BridgeCredential{}, false
}

func (i *instance) stop() {
	i.stopping.Store(true)
	_ = i.server.Stop()
}
