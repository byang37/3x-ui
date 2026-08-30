package job

import (
	"reflect"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
	webservice "github.com/mhsanaei/3x-ui/v3/internal/web/service"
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
	reconciled   []mieru.InstanceConfig
	generation   uint64
	reconcileGen uint64
	deltas       []mieru.TrafficDelta
	destinations []mieru.DestinationObservation
	online       []string
}

func (m *fakeMieruJobManager) Generation() uint64 { return m.generation }

func (m *fakeMieruJobManager) ReconcileAt(desired []mieru.InstanceConfig, generation uint64) error {
	m.reconciled = desired
	m.reconcileGen = generation
	return nil
}

func (m *fakeMieruJobManager) CollectTraffic() ([]mieru.TrafficDelta, []string) {
	return m.deltas, m.online
}

func (m *fakeMieruJobManager) CollectDestinations() []mieru.DestinationObservation {
	return m.destinations
}

type fakeMieruDestinationCollector struct {
	observations []webservice.DestinationObservation
	traffics     []*xray.ClientTraffic
}

func (c *fakeMieruDestinationCollector) CollectObserved(observations []webservice.DestinationObservation, traffics []*xray.ClientTraffic, _ time.Time) error {
	c.observations = observations
	c.traffics = traffics
	return nil
}

func TestMieruJobSubmitsClientOnlyTrafficAndOnlineState(t *testing.T) {
	desired := []mieru.InstanceConfig{{ID: 1, Tag: "cm-entry"}}
	service := &fakeMieruJobService{desired: desired}
	manager := &fakeMieruJobManager{
		generation: 41,
		deltas:     []mieru.TrafficDelta{{InboundID: 1, Tag: "cm-entry", Email: "alice", Up: 12, Down: 34}},
		destinations: []mieru.DestinationObservation{{
			At: time.Unix(123, 0), InboundID: 1, Tag: "cm-entry", Email: "alice", Target: "example.com", TargetType: mieru.DestinationTypeDomain,
		}},
		online: []string{"alice"},
	}
	collector := &fakeMieruDestinationCollector{}
	job := newMieruJob(service, manager, collector)

	job.Run()
	if len(service.inbound) != 0 {
		t.Fatalf("inbound traffic must be left to Xray, got %+v", service.inbound)
	}
	wantClients := []*xray.ClientTraffic{{Email: "alice", InboundId: 1, Up: 12, Down: 34}}
	if !reflect.DeepEqual(service.clients, wantClients) {
		t.Fatalf("clients = %+v, want %+v", service.clients, wantClients)
	}
	if !reflect.DeepEqual(service.onlineEmails, []string{"alice"}) || !reflect.DeepEqual(service.onlineTags, []string{"cm-entry"}) {
		t.Fatalf("online = emails:%v tags:%v", service.onlineEmails, service.onlineTags)
	}
	if !reflect.DeepEqual(manager.reconciled, desired) {
		t.Fatalf("reconciled = %+v", manager.reconciled)
	}
	if manager.reconcileGen != manager.generation {
		t.Fatalf("reconcile generation = %d, want snapshot %d", manager.reconcileGen, manager.generation)
	}
	if len(collector.observations) != 1 || collector.observations[0].Email != "alice" || collector.observations[0].InboundTag != "cm-entry" || collector.observations[0].Target != "example.com" {
		t.Fatalf("destination observations = %+v", collector.observations)
	}
	if !reflect.DeepEqual(collector.traffics, wantClients) {
		t.Fatalf("destination traffics = %+v, want %+v", collector.traffics, wantClients)
	}
}

func TestMieruJobFlushCollectsWithoutStartingServers(t *testing.T) {
	desired := []mieru.InstanceConfig{{ID: 1, Tag: "cm-entry"}}
	service := &fakeMieruJobService{desired: desired}
	manager := &fakeMieruJobManager{
		deltas: []mieru.TrafficDelta{{InboundID: 1, Tag: "cm-entry", Email: "alice", Up: 7, Down: 9}},
	}
	job := newMieruJob(service, manager, &fakeMieruDestinationCollector{})

	job.Flush()
	if manager.reconciled != nil {
		t.Fatalf("shutdown flush must not reconcile or start servers: %+v", manager.reconciled)
	}
	if len(service.clients) != 1 || service.clients[0].Up != 7 || service.clients[0].Down != 9 {
		t.Fatalf("clients = %+v", service.clients)
	}
}
