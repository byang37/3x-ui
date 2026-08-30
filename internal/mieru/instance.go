package mieru

import "context"

type instance struct {
	config   InstanceConfig
	endpoint BridgeEndpoint
	server   runtimeServer
	traffic  *TrafficStore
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
			return
		}
		session := i.traffic.Begin(i.config.ID, i.config.Tag, accepted.User, accepted.Conn)
		credential, ok := i.bridgeCredential(accepted.User)
		if !ok {
			session.Close()
			_ = accepted.Conn.Close()
			continue
		}
		go func() {
			defer session.Close()
			defer accepted.Conn.Close()
			_ = bridgeRequest(context.Background(), i.endpoint, credential, accepted.Conn, accepted.Request, session)
		}()
	}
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
	_ = i.server.Stop()
}
