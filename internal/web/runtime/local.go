package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/mieru"
	"github.com/mhsanaei/3x-ui/v3/internal/mtproto"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

type LocalDeps struct {
	APIPort        func() int
	SetNeedRestart func()
	MieruManager   MieruManager
	AddXrayInbound func([]byte) error
	DelXrayInbound func(string) error
}

type MieruManager interface {
	Ensure(mieru.InstanceConfig) error
	Remove(int)
	ResetClient(int, string)
	ResetInbound(int)
	ResetAll()
}

type Local struct {
	deps LocalDeps
	mu   sync.Mutex
}

func NewLocal(deps LocalDeps) *Local {
	return &Local{deps: deps}
}

func (l *Local) Name() string { return "local" }

func (l *Local) withAPI(fn func(api *xray.XrayAPI) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	port := l.deps.APIPort()
	if port <= 0 {
		return errors.New("local xray is not running")
	}
	var api xray.XrayAPI
	if err := api.Init(port); err != nil {
		return err
	}
	defer api.Close()
	return fn(&api)
}

func (l *Local) AddInbound(_ context.Context, ib *model.Inbound) error {
	if ib.Protocol == model.MTProto {
		inst, ok := mtproto.InstanceFromInbound(ib)
		if !ok {
			return nil
		}
		return mtproto.GetManager().Ensure(inst)
	}
	if ib.Protocol == model.Mieru {
		config, err := mieru.ParseInbound(ib)
		if err != nil {
			return err
		}
		bridge, err := mieru.XrayBridgeInbound(ib.Id, ib.Tag, config.Users)
		if err != nil {
			return err
		}
		body, err := json.MarshalIndent(bridge, "", "  ")
		if err != nil {
			return err
		}
		if err := l.addXrayInbound(body); err != nil {
			return err
		}
		if err := l.mieruManager().Ensure(config); err != nil {
			_ = l.delXrayInbound(ib.Tag)
			return err
		}
		return nil
	}
	body, err := json.MarshalIndent(ib.GenXrayInboundConfig(), "", "  ")
	if err != nil {
		return err
	}
	return l.addXrayInbound(body)
}

func (l *Local) DelInbound(_ context.Context, ib *model.Inbound) error {
	if ib.Protocol == model.MTProto {
		mtproto.GetManager().Remove(ib.Id)
		return nil
	}
	if ib.Protocol == model.Mieru {
		l.mieruManager().Remove(ib.Id)
		return l.delXrayInbound(ib.Tag)
	}
	return l.delXrayInbound(ib.Tag)
}

func (l *Local) mieruManager() MieruManager {
	if l.deps.MieruManager != nil {
		return l.deps.MieruManager
	}
	return mieru.GetManager()
}

func (l *Local) addXrayInbound(body []byte) error {
	if l.deps.AddXrayInbound != nil {
		return l.deps.AddXrayInbound(body)
	}
	return l.withAPI(func(api *xray.XrayAPI) error { return api.AddInbound(body) })
}

func (l *Local) delXrayInbound(tag string) error {
	if l.deps.DelXrayInbound != nil {
		return l.deps.DelXrayInbound(tag)
	}
	return l.withAPI(func(api *xray.XrayAPI) error { return api.DelInbound(tag) })
}

func (l *Local) UpdateInbound(ctx context.Context, oldIb, newIb *model.Inbound) error {
	if oldIb.Protocol == model.MTProto || newIb.Protocol == model.MTProto {
		return l.updateMtprotoInbound(ctx, oldIb, newIb)
	}
	if oldIb.Protocol == model.Mieru || newIb.Protocol == model.Mieru {
		return l.updateMieruInbound(ctx, oldIb, newIb)
	}
	_ = l.DelInbound(ctx, oldIb)
	if !newIb.Enable {
		return nil
	}
	return l.AddInbound(ctx, newIb)
}

func (l *Local) updateMieruInbound(ctx context.Context, oldIb, newIb *model.Inbound) error {
	if oldIb.Protocol != model.Mieru || newIb.Protocol != model.Mieru {
		_ = l.DelInbound(ctx, oldIb)
		if !newIb.Enable {
			return nil
		}
		return l.AddInbound(ctx, newIb)
	}
	if !newIb.Enable {
		return l.DelInbound(ctx, oldIb)
	}
	if !oldIb.Enable || oldIb.Tag != newIb.Tag {
		if oldIb.Enable {
			_ = l.DelInbound(ctx, oldIb)
		}
		return l.AddInbound(ctx, newIb)
	}
	config, err := mieru.ParseInbound(newIb)
	if errors.Is(err, mieru.ErrNoUsers) {
		return l.DelInbound(ctx, oldIb)
	}
	if err != nil {
		return err
	}
	oldConfig, oldErr := mieru.ParseInbound(oldIb)
	if oldErr == nil && reflect.DeepEqual(oldConfig.Users, config.Users) {
		return l.mieruManager().Ensure(config)
	}
	return l.replaceMieruBridge(config)
}

// updateMtprotoInbound applies an inbound update without the Del+Add sequence
// the xray path uses: Remove would drop the manager's fingerprint state, which
// is what lets Ensure keep the running mtg process (and its live connections)
// when nothing in the generated config changed. The sidecar is only stopped
// when the inbound is disabled, loses its last active secret, or moves to a
// different protocol.
func (l *Local) updateMtprotoInbound(ctx context.Context, oldIb, newIb *model.Inbound) error {
	if oldIb.Protocol == model.MTProto && newIb.Protocol != model.MTProto {
		mtproto.GetManager().Remove(oldIb.Id)
		if !newIb.Enable {
			return nil
		}
		return l.AddInbound(ctx, newIb)
	}
	if oldIb.Protocol != model.MTProto {
		_ = l.DelInbound(ctx, oldIb)
	}
	if !newIb.Enable {
		mtproto.GetManager().Remove(newIb.Id)
		return nil
	}
	inst, ok := mtproto.InstanceFromInbound(newIb)
	if !ok {
		mtproto.GetManager().Remove(newIb.Id)
		return nil
	}
	return mtproto.GetManager().Ensure(inst)
}

func (l *Local) AddUser(_ context.Context, ib *model.Inbound, userMap map[string]any) error {
	if ib.Protocol == model.MTProto {
		return nil
	}
	if ib.Protocol == model.Mieru {
		return l.reconcileMieru(ib)
	}
	return l.withAPI(func(api *xray.XrayAPI) error {
		return api.AddUser(string(ib.Protocol), ib.Tag, userMap)
	})
}

func (l *Local) RemoveUser(_ context.Context, ib *model.Inbound, email string) error {
	if ib.Protocol == model.MTProto {
		return nil
	}
	if ib.Protocol == model.Mieru {
		return l.reconcileMieru(ib)
	}
	return l.withAPI(func(api *xray.XrayAPI) error {
		return api.RemoveUser(ib.Tag, email)
	})
}

func (l *Local) AddClient(ctx context.Context, ib *model.Inbound, client model.Client) error {
	if !client.Enable {
		return nil
	}
	user := map[string]any{
		"email":        client.Email,
		"id":           client.ID,
		"security":     client.Security,
		"flow":         client.Flow,
		"auth":         client.Auth,
		"password":     client.Password,
		"publicKey":    client.PublicKey,
		"allowedIPs":   client.AllowedIPs,
		"preSharedKey": client.PreSharedKey,
		"keepAlive":    wgKeepAlive(client.KeepAlive),
	}
	return l.AddUser(ctx, ib, user)
}

func (l *Local) DeleteUser(ctx context.Context, ib *model.Inbound, email string) error {
	if email == "" {
		return nil
	}
	if err := l.RemoveUser(ctx, ib, email); err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil
		}
		return err
	}
	return nil
}

func (l *Local) DeleteClient(context.Context, string) error {
	return nil
}

func (l *Local) UpdateUser(ctx context.Context, ib *model.Inbound, oldEmail string, payload model.Client) error {
	if ib.Protocol == model.Mieru {
		return l.reconcileMieru(ib)
	}
	if oldEmail != "" {
		if err := l.RemoveUser(ctx, ib, oldEmail); err != nil && !strings.Contains(err.Error(), "not found") {
			return err
		}
	}
	if !payload.Enable {
		return nil
	}
	user := map[string]any{
		"email":        payload.Email,
		"id":           payload.ID,
		"security":     payload.Security,
		"flow":         payload.Flow,
		"auth":         payload.Auth,
		"password":     payload.Password,
		"publicKey":    payload.PublicKey,
		"allowedIPs":   payload.AllowedIPs,
		"preSharedKey": payload.PreSharedKey,
		"keepAlive":    wgKeepAlive(payload.KeepAlive),
	}
	return l.AddUser(ctx, ib, user)
}

func (l *Local) reconcileMieru(inbound *model.Inbound) error {
	config, err := mieru.ParseInbound(inbound)
	if errors.Is(err, mieru.ErrNoUsers) {
		l.mieruManager().Remove(inbound.Id)
		return l.delXrayInbound(inbound.Tag)
	}
	if err != nil {
		return err
	}
	return l.replaceMieruBridge(config)
}

func (l *Local) replaceMieruBridge(config mieru.InstanceConfig) error {
	bridge, err := mieru.XrayBridgeInbound(config.ID, config.Tag, config.Users)
	if err != nil {
		return err
	}
	body, err := json.MarshalIndent(bridge, "", "  ")
	if err != nil {
		return err
	}
	if err := l.delXrayInbound(config.Tag); err != nil {
		return err
	}
	if err := l.addXrayInbound(body); err != nil {
		return err
	}
	return l.mieruManager().Ensure(config)
}

func wgKeepAlive(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	return strconv.Itoa(seconds)
}

func (l *Local) RestartXray(_ context.Context) error {
	if l.deps.SetNeedRestart != nil {
		l.deps.SetNeedRestart()
	}
	return nil
}

func (l *Local) ResetClientTraffic(_ context.Context, inbound *model.Inbound, email string) error {
	if inbound != nil && inbound.Protocol == model.Mieru {
		l.mieruManager().ResetClient(inbound.Id, email)
	}
	return nil
}

func (l *Local) ResetAllTraffics(_ context.Context) error {
	l.mieruManager().ResetAll()
	return nil
}

func (l *Local) ResetInboundTraffic(_ context.Context, inbound *model.Inbound) error {
	if inbound != nil && inbound.Protocol == model.Mieru {
		l.mieruManager().ResetInbound(inbound.Id)
	}
	return nil
}
