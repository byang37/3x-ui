package mieru

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
)

var ErrUnsupportedPlatform = errors.New("local Mieru runtime requires Linux")
var ErrStaleReconcile = errors.New("Mieru desired-state snapshot is stale")

type serverFactory func(InstanceConfig) (runtimeServer, error)

type Manager struct {
	mu         sync.Mutex
	instances  map[int]*instance
	factory    serverFactory
	traffic    *TrafficStore
	generation uint64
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
	m.mu.Lock()
	defer m.mu.Unlock()
	err := m.ensureLocked(config)
	m.generation++
	return err
}

func (m *Manager) ensureLocked(config InstanceConfig) error {
	if config.ID <= 0 {
		return fmt.Errorf("invalid Mieru inbound ID %d", config.ID)
	}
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
	m.mu.Lock()
	err := m.reconcileLocked(desired)
	m.mu.Unlock()
	return err
}

func (m *Manager) Generation() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.generation
}

func (m *Manager) ReconcileAt(desired []InstanceConfig, generation uint64) error {
	m.mu.Lock()
	if m.generation != generation {
		m.mu.Unlock()
		return ErrStaleReconcile
	}
	err := m.reconcileLocked(desired)
	m.mu.Unlock()
	return err
}

func (m *Manager) reconcileLocked(desired []InstanceConfig) error {
	wanted := make(map[int]struct{}, len(desired))
	for _, config := range desired {
		wanted[config.ID] = struct{}{}
		if err := m.ensureLocked(config); err != nil {
			return err
		}
	}
	missing := make([]int, 0)
	for id := range m.instances {
		if _, ok := wanted[id]; !ok {
			missing = append(missing, id)
		}
	}
	for _, id := range missing {
		m.removeLocked(id)
	}
	return nil
}

func (m *Manager) Remove(inboundID int) {
	m.mu.Lock()
	m.removeLocked(inboundID)
	m.generation++
	m.mu.Unlock()
}

func (m *Manager) removeLocked(inboundID int) {
	current := m.instances[inboundID]
	delete(m.instances, inboundID)
	if current != nil {
		current.stop()
	}
	ReleaseBridge(inboundID)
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
