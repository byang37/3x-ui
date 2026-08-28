package job

import (
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type fakeMieruJobService struct {
	desired      []mieru.InstanceConfig
	inbound      []*xray.Traffic
	clients      []*xray.ClientTraffic
	onlineEmails []string
	onlineTags   []string
}

func (s *fakeMieruJobService) DesiredMieruInstances() ([]mieru.InstanceConfig, error) {
	return s.desired, nil
}

func (s *fakeMieruJobService) AddTraffic(inbound []*xray.Traffic, clients []*xray.ClientTraffic) (bool, bool, error) {
	s.inbound = inbound
	s.clients = clients
	return false, false, nil
}

func (s *fakeMieruJobService) RefreshLocalOnlineClients(emails, tags []string) {
	s.onlineEmails = emails
	s.onlineTags = tags
}

type fakeMieruJobManager struct {
	reconciled []mieru.InstanceConfig
	deltas     []mieru.TrafficDelta
	online     []string
}

func (m *fakeMieruJobManager) Reconcile(desired []mieru.InstanceConfig) error {
	m.reconciled = desired
	return nil
}

func (m *fakeMieruJobManager) CollectTraffic() ([]mieru.TrafficDelta, []string) {
	return m.deltas, m.online
}

func TestMieruJobSubmitsClientOnlyTrafficAndOnlineState(t *testing.T) {
	desired := []mieru.InstanceConfig{{ID: 1, Tag: "cm-entry"}}
	service := &fakeMieruJobService{desired: desired}
	manager := &fakeMieruJobManager{
		deltas: []mieru.TrafficDelta{{InboundID: 1, Tag: "cm-entry", Email: "alice", Up: 12, Down: 34}},
		online: []string{"alice"},
	}
	job := newMieruJob(service, manager)

	job.Run()
	if len(service.inbound) != 0 {
		t.Fatalf("inbound traffic must be left to Xray, got %+v", service.inbound)
	}
	wantClients := []*xray.ClientTraffic{{Email: "alice", Up: 12, Down: 34}}
	if !reflect.DeepEqual(service.clients, wantClients) {
		t.Fatalf("clients = %+v, want %+v", service.clients, wantClients)
	}
	if !reflect.DeepEqual(service.onlineEmails, []string{"alice"}) || !reflect.DeepEqual(service.onlineTags, []string{"cm-entry"}) {
		t.Fatalf("online = emails:%v tags:%v", service.onlineEmails, service.onlineTags)
	}
	if !reflect.DeepEqual(manager.reconciled, desired) {
		t.Fatalf("reconciled = %+v", manager.reconciled)
	}
}

func TestMieruJobFlushCollectsWithoutStartingServers(t *testing.T) {
	desired := []mieru.InstanceConfig{{ID: 1, Tag: "cm-entry"}}
	service := &fakeMieruJobService{desired: desired}
	manager := &fakeMieruJobManager{
		deltas: []mieru.TrafficDelta{{InboundID: 1, Tag: "cm-entry", Email: "alice", Up: 7, Down: 9}},
	}
	job := newMieruJob(service, manager)

	job.Flush()
	if manager.reconciled != nil {
		t.Fatalf("shutdown flush must not reconcile or start servers: %+v", manager.reconciled)
	}
	if len(service.clients) != 1 || service.clients[0].Up != 7 || service.clients[0].Down != 9 {
		t.Fatalf("clients = %+v", service.clients)
	}
}
