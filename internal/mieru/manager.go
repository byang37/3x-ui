package mieru

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
)

var ErrUnsupportedPlatform = errors.New("local Mieru runtime requires Linux")

type serverFactory func(InstanceConfig) (runtimeServer, error)

type Manager struct {
	mu        sync.Mutex
	instances map[int]*instance
	factory   serverFactory
	traffic   *TrafficStore
}

func NewManager() *Manager {
	return newManagerWithFactory(platformServerFactory)
}

func newManagerWithFactory(factory serverFactory) *Manager {
	return &Manager{
		instances: make(map[int]*instance),
		factory:   factory,
		traffic:   NewTrafficStore(),
	}
}

func (m *Manager) Ensure(config InstanceConfig) error {
	if config.ID <= 0 {
		return fmt.Errorf("invalid Mieru inbound ID %d", config.ID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.instances[config.ID]
	endpoint, err := BridgeFor(config.ID)
	if err != nil {
		return err
	}
	if current != nil && current.endpoint == endpoint && reflect.DeepEqual(current.config, config) {
		return nil
	}
	server, err := m.factory(config)
	if err != nil {
		return err
	}
	if current != nil {
		current.stop()
		delete(m.instances, config.ID)
		for _, email := range revokedUsers(current.config.Users, config.Users) {
			m.traffic.CloseClient(config.ID, email)
		}
	}
	next, err := startInstance(config, endpoint, server, m.traffic)
	if err != nil {
		return err
	}
	m.instances[config.ID] = next
	return nil
}

func (m *Manager) Reconcile(desired []InstanceConfig) error {
	wanted := make(map[int]struct{}, len(desired))
	for _, config := range desired {
		wanted[config.ID] = struct{}{}
		if err := m.Ensure(config); err != nil {
			return err
		}
	}
	m.mu.Lock()
	missing := make([]int, 0)
	for id := range m.instances {
		if _, ok := wanted[id]; !ok {
			missing = append(missing, id)
		}
	}
	m.mu.Unlock()
	for _, id := range missing {
		m.Remove(id)
	}
	return nil
}

func (m *Manager) Remove(inboundID int) {
	m.mu.Lock()
	current := m.instances[inboundID]
	delete(m.instances, inboundID)
	if current != nil {
		current.stop()
	}
	ReleaseBridge(inboundID)
	m.mu.Unlock()
	m.traffic.CloseInbound(inboundID)
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]int, 0, len(m.instances))
	for id := range m.instances {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Remove(id)
	}
}

func (m *Manager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.instances)
}

func (m *Manager) CollectTraffic() ([]TrafficDelta, []string) {
	return m.traffic.Collect()
}

func (m *Manager) CollectDestinations() []DestinationObservation {
	return m.traffic.CollectDestinations()
}

func (m *Manager) ResetClient(inboundID int, email string) {
	m.traffic.ResetClient(inboundID, email)
}

func (m *Manager) ResetInbound(inboundID int) {
	m.traffic.ResetInbound(inboundID)
}

func (m *Manager) ResetAll() {
	m.traffic.ResetAll()
}

func revokedUsers(oldUsers, newUsers []User) []string {
	current := make(map[string]string, len(newUsers))
	for _, user := range newUsers {
		current[user.Name] = user.Password
	}
	revoked := make([]string, 0)
	for _, user := range oldUsers {
		if password, ok := current[user.Name]; !ok || password != user.Password {
			revoked = append(revoked, user.Name)
		}
	}
	return revoked
}

var globalManager = NewManager()

func GetManager() *Manager {
	return globalManager
}
