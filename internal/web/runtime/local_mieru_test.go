package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
)

type fakeMieruManager struct {
	events    *[]string
	ensureErr error
	ensured   []mieru.InstanceConfig
	removed   []int
	clients   []string
	inbounds  []int
	resetAll  int
}

func (m *fakeMieruManager) Ensure(config mieru.InstanceConfig) error {
	*m.events = append(*m.events, "mieru.ensure")
	m.ensured = append(m.ensured, config)
	return m.ensureErr
}

func (m *fakeMieruManager) Remove(id int) {
	*m.events = append(*m.events, "mieru.remove")
	m.removed = append(m.removed, id)
}

func (m *fakeMieruManager) ResetClient(id int, email string) {
	m.clients = append(m.clients, email)
}

func (m *fakeMieruManager) ResetInbound(id int) {
	m.inbounds = append(m.inbounds, id)
}

func (m *fakeMieruManager) ResetAll() { m.resetAll++ }

func TestLocalAddMieruAddsBridgeBeforeStartingServer(t *testing.T) {
	events := make([]string, 0)
	manager := &fakeMieruManager{events: &events}
	local := NewLocal(LocalDeps{
		MieruManager: manager,
		AddXrayInbound: func([]byte) error {
			events = append(events, "xray.add")
			return nil
		},
		DelXrayInbound: func(string) error {
			events = append(events, "xray.del")
			return nil
		},
	})
	inbound := runtimeMieruInbound()

	if err := local.AddInbound(context.Background(), inbound); err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	wantEvents := []string{"xray.add", "mieru.ensure"}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("events = %#v, want %#v", events, wantEvents)
	}
	if len(manager.ensured) != 1 || manager.ensured[0].ID != inbound.Id {
		t.Fatalf("ensured = %+v", manager.ensured)
	}
}

func TestLocalAddMieruRollsBackBridgeWhenServerFails(t *testing.T) {
	events := make([]string, 0)
	manager := &fakeMieruManager{events: &events, ensureErr: errors.New("start failed")}
	local := NewLocal(LocalDeps{
		MieruManager: manager,
		AddXrayInbound: func([]byte) error {
			events = append(events, "xray.add")
			return nil
		},
		DelXrayInbound: func(string) error {
			events = append(events, "xray.del")
			return nil
		},
	})

	err := local.AddInbound(context.Background(), runtimeMieruInbound())
	if err == nil || err.Error() != "start failed" {
		t.Fatalf("error = %v", err)
	}
	wantEvents := []string{"xray.add", "mieru.ensure", "xray.del"}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("events = %#v, want %#v", events, wantEvents)
	}
}

func TestLocalDeleteMieruStopsServerBeforeRemovingBridge(t *testing.T) {
	events := make([]string, 0)
	manager := &fakeMieruManager{events: &events}
	local := NewLocal(LocalDeps{
		MieruManager: manager,
		DelXrayInbound: func(string) error {
			events = append(events, "xray.del")
			return nil
		},
	})
	inbound := runtimeMieruInbound()

	if err := local.DelInbound(context.Background(), inbound); err != nil {
		t.Fatalf("DelInbound: %v", err)
	}
	wantEvents := []string{"mieru.remove", "xray.del"}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("events = %#v, want %#v", events, wantEvents)
	}
}

func TestLocalUpdateMieruReplacesAuthenticatedBridge(t *testing.T) {
	events := make([]string, 0)
	manager := &fakeMieruManager{events: &events}
	local := NewLocal(LocalDeps{
		MieruManager: manager,
		AddXrayInbound: func([]byte) error {
			events = append(events, "xray.add")
			return nil
		},
		DelXrayInbound: func(string) error {
			events = append(events, "xray.del")
			return nil
		},
	})
	oldInbound := runtimeMieruInbound()
	newInbound := runtimeMieruInbound()
	newInbound.Settings = `{"clients":[{"email":"alice","password":"changed","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`

	if err := local.UpdateInbound(context.Background(), oldInbound, newInbound); err != nil {
		t.Fatalf("UpdateInbound: %v", err)
	}
	if want := []string{"xray.del", "xray.add", "mieru.ensure"}; !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %#v, want %#v", events, want)
	}
}

func TestLocalUpdateMieruProtocolTransitionsApplyBothRuntimes(t *testing.T) {
	t.Run("from mieru", func(t *testing.T) {
		events := make([]string, 0)
		manager := &fakeMieruManager{events: &events}
		local := NewLocal(LocalDeps{
			MieruManager: manager,
			AddXrayInbound: func([]byte) error {
				events = append(events, "xray.add")
				return nil
			},
			DelXrayInbound: func(string) error {
				events = append(events, "xray.del")
				return nil
			},
		})
		ordinary := &model.Inbound{Id: 9301, Tag: "runtime-vless", Enable: true, Protocol: model.VLESS, Settings: `{}`}

		if err := local.UpdateInbound(context.Background(), runtimeMieruInbound(), ordinary); err != nil {
			t.Fatalf("UpdateInbound: %v", err)
		}
		if want := []string{"mieru.remove", "xray.del", "xray.add"}; !reflect.DeepEqual(events, want) {
			t.Fatalf("events = %#v, want %#v", events, want)
		}
	})

	t.Run("to mieru", func(t *testing.T) {
		events := make([]string, 0)
		manager := &fakeMieruManager{events: &events}
		local := NewLocal(LocalDeps{
			MieruManager: manager,
			AddXrayInbound: func([]byte) error {
				events = append(events, "xray.add")
				return nil
			},
			DelXrayInbound: func(string) error {
				events = append(events, "xray.del")
				return nil
			},
		})
		ordinary := &model.Inbound{Id: 9301, Tag: "runtime-vless", Enable: true, Protocol: model.VLESS, Settings: `{}`}

		if err := local.UpdateInbound(context.Background(), ordinary, runtimeMieruInbound()); err != nil {
			t.Fatalf("UpdateInbound: %v", err)
		}
		if want := []string{"xray.del", "xray.add", "mieru.ensure"}; !reflect.DeepEqual(events, want) {
			t.Fatalf("events = %#v, want %#v", events, want)
		}
	})
}

func TestLocalMieruClientMutationsReconcileFullInbound(t *testing.T) {
	events := make([]string, 0)
	manager := &fakeMieruManager{events: &events}
	local := NewLocal(LocalDeps{
		MieruManager: manager,
		AddXrayInbound: func([]byte) error {
			events = append(events, "xray.add")
			return nil
		},
		DelXrayInbound: func(string) error {
			events = append(events, "xray.del")
			return nil
		},
	})
	inbound := runtimeMieruInbound()

	if err := local.AddUser(context.Background(), inbound, map[string]any{"email": "alice"}); err != nil {
		t.Fatalf("AddUser: %v", err)
	}
	if err := local.UpdateUser(context.Background(), inbound, "alice", model.Client{Email: "alice"}); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}
	if err := local.RemoveUser(context.Background(), inbound, "alice"); err != nil {
		t.Fatalf("RemoveUser: %v", err)
	}
	if want := []string{
		"xray.del", "xray.add", "mieru.ensure",
		"xray.del", "xray.add", "mieru.ensure",
		"xray.del", "xray.add", "mieru.ensure",
	}; !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %#v, want %#v", events, want)
	}
}

func TestLocalMieruTrafficResetsReachManager(t *testing.T) {
	events := make([]string, 0)
	manager := &fakeMieruManager{events: &events}
	local := NewLocal(LocalDeps{MieruManager: manager})
	inbound := runtimeMieruInbound()

	if err := local.ResetClientTraffic(context.Background(), inbound, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := local.ResetInboundTraffic(context.Background(), inbound); err != nil {
		t.Fatal(err)
	}
	if err := local.ResetAllTraffics(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(manager.clients, []string{"alice"}) || !reflect.DeepEqual(manager.inbounds, []int{inbound.Id}) || manager.resetAll != 1 {
		t.Fatalf("resets = clients:%v inbounds:%v all:%d", manager.clients, manager.inbounds, manager.resetAll)
	}
}

func runtimeMieruInbound() *model.Inbound {
	return &model.Inbound{
		Id:       9301,
		Tag:      "runtime-mieru",
		Enable:   true,
		Listen:   "0.0.0.0",
		Port:     443,
		Protocol: model.Mieru,
		Settings: `{"clients":[{"email":"alice","password":"secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`,
	}
}
