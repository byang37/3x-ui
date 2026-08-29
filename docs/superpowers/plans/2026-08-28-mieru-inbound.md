# Mieru Inbound Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a production-ready, multi-node Mieru inbound whose traffic enters Xray routing through an internal SOCKS bridge and participates in all existing client traffic controls.

**Architecture:** Embed Mieru's official `apis/server` implementation behind `internal/mieru`. Each Mieru inbound owns an embedded server and forwards accepted SOCKS requests to a loopback Xray SOCKS inbound carrying the original routing tag. Existing Runtime and traffic services remain authoritative for mutations, quota, expiry, resets, online state, and node aggregation.

**Tech Stack:** Go 1.26, Mieru v3.36.0, Xray-core, GORM, React 19, TypeScript strict, Zod, Ant Design 6, Vitest.

**Spec:** `docs/superpowers/specs/2026-08-28-mieru-inbound-design.md`

## Global Constraints

- Mieru runtime is supported on Linux local and Linux remote nodes only.
- A Windows panel may manage remote Linux nodes but local Windows Mieru returns a typed error.
- No outbound selection is stored in Mieru inbound settings.
- Every Mieru inbound always routes through an internal Xray SOCKS bridge with the original inbound tag.
- All direct Mieru imports remain under `internal/mieru` except the version declaration in `go.mod`.
- Mieru is pinned to `v3.36.0`; Linux startup also checks upstream `version.AppVersion` before creating a server.
- State-changing operations dispatch through `internal/web/runtime.Runtime`.
- Mieru client identity is `Client.Email`; authentication uses `Client.Password`.
- Comments in committed Go and TypeScript are at most two lines.
- Every new English localization key is present in all 13 locale JSON files.
- Production behavior is implemented only after its failing test has been observed.

---

### Task 1: Protocol model and validated project configuration

**Files:**
- Modify: `go.mod`
- Modify: `go.sum`
- Modify: `internal/database/model/model.go`
- Create: `internal/mieru/config.go`
- Create: `internal/mieru/config_test.go`

**Interfaces:**
- Produces: `model.Mieru Protocol = "mieru"`
- Produces: `mieru.Settings`, `mieru.PortBinding`, `mieru.User`, `mieru.InstanceConfig`
- Produces: `mieru.ParseInbound(*model.Inbound) (mieru.InstanceConfig, error)`
- Produces: `mieru.ExpandBindings([]mieru.PortBinding) ([]mieru.BoundPort, error)`

- [ ] **Step 1: Write failing model and configuration tests**

```go
func TestParseInboundBuildsIndependentMieruConfig(t *testing.T) {
    ib := &model.Inbound{Id: 7, Tag: "cm-entry", Listen: "0.0.0.0", Port: 443, Protocol: model.Mieru,
        Settings: `{"clients":[{"email":"alice","password":"secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}],"mtu":1400}`}
    got, err := ParseInbound(ib)
    if err != nil { t.Fatalf("ParseInbound: %v", err) }
    if got.ID != 7 || got.Tag != "cm-entry" || got.Users[0].Name != "alice" { t.Fatalf("config = %+v", got) }
}

func TestParseInboundRejectsUsernameOver64Bytes(t *testing.T) {
    name := strings.Repeat("x", 65)
    ib := &model.Inbound{Protocol: model.Mieru, Settings: fmt.Sprintf(
        `{"clients":[{"email":%q,"password":"secret","enable":true}],"portBindings":[{"port":443,"protocol":"TCP"}]}`, name)}
    _, err := ParseInbound(ib)
    if !errors.Is(err, ErrInvalidUser) { t.Fatalf("error = %v, want ErrInvalidUser", err) }
}

func TestExpandBindingsExpandsTransportRanges(t *testing.T) {
    got, err := ExpandBindings([]PortBinding{{Port: 443, Protocol: "TCP"}, {PortRange: "20000-20002", Protocol: "UDP"}})
    if err != nil { t.Fatal(err) }
    want := []BoundPort{{Port: 443, Protocol: "TCP"}, {Port: 20000, Protocol: "UDP"}, {Port: 20001, Protocol: "UDP"}, {Port: 20002, Protocol: "UDP"}}
    if !reflect.DeepEqual(got, want) { t.Fatalf("ports = %#v, want %#v", got, want) }
}
```

- [ ] **Step 2: Run tests and confirm RED**

Run: `go test ./internal/mieru ./internal/database/model`

Expected: compilation fails because `model.Mieru`, `ParseInbound`, and configuration types do not exist.

- [ ] **Step 3: Add Mieru v3.36.0 and implement minimal parsing**

`ParseInbound` must decode `trafficPattern` with Mieru's traffic-pattern API, validate 1..64 byte usernames/passwords, validate MTU and bindings, omit disabled users, and translate only inside `internal/mieru` to `appctlpb.ServerConfig`.

- [ ] **Step 4: Run focused tests and formatting**

Run: `gofumpt -w internal/mieru internal/database/model/model.go && go test ./internal/mieru ./internal/database/model`

- [ ] **Step 5: Commit**

```text
feat(mieru): add validated inbound configuration
```

### Task 2: Runtime-local Xray bridge registry and config injection

**Files:**
- Create: `internal/mieru/bridge_registry.go`
- Create: `internal/mieru/bridge_registry_test.go`
- Modify: `internal/web/service/xray.go`
- Modify: `internal/web/service/xray_config_inject_test.go`

**Interfaces:**
- Produces: `mieru.BridgeEndpoint { Host string; Port int }`
- Produces: `mieru.BridgeFor(inboundID int) (mieru.BridgeEndpoint, error)`
- Produces: `mieru.ReleaseBridge(inboundID int)` and `mieru.ResetBridgeRegistryForTest()` in a `_test.go` helper only
- Produces: `injectMieruBridges(*xray.Config, []*model.Inbound) error`

- [ ] **Step 1: Write failing registry behavior tests**

```go
func TestBridgeForIsStableAndLoopbackOnly(t *testing.T) {
    first, err := BridgeFor(9)
    if err != nil { t.Fatal(err) }
    second, err := BridgeFor(9)
    if err != nil { t.Fatal(err) }
    if first != second || first.Host != "127.0.0.1" || first.Port < 1 { t.Fatalf("endpoints = %+v %+v", first, second) }
}
```

Add a service test asserting an enabled Mieru DB inbound is absent as native
Mieru but present as one loopback `socks` inbound with `udp:true` and the same tag.

- [ ] **Step 2: Run tests and confirm RED**

Run: `go test ./internal/mieru ./internal/web/service -run 'MieruBridge|BridgeFor'`

- [ ] **Step 3: Implement registry and inject bridge configs**

Allocate ports by briefly binding `127.0.0.1:0`, retain the selected endpoint
in a mutex-protected map, and reject release of unrelated entries. Filter Mieru
from the native Xray inbound loop before bridge injection.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/mieru ./internal/web/service -run 'MieruBridge|BridgeFor|XrayConfig'`

- [ ] **Step 5: Commit**

```text
feat(mieru): inject routed xray socks bridges
```

### Task 3: SOCKS bridge, payload accounting, and UDP associate

**Files:**
- Create: `internal/mieru/bridge.go`
- Create: `internal/mieru/bridge_tcp.go`
- Create: `internal/mieru/bridge_udp.go`
- Create: `internal/mieru/bridge_test.go`
- Create: `internal/mieru/traffic.go`
- Create: `internal/mieru/traffic_test.go`

**Interfaces:**
- Produces: `bridgeRequest(ctx context.Context, endpoint BridgeEndpoint, client net.Conn, req Request, counter *SessionCounter) error`
- Produces: `TrafficDelta { InboundID int; Tag, Email string; Up, Down int64 }`
- Produces: `TrafficStore.Begin(inboundID int, tag, email string, conn net.Conn) *SessionCounter`
- Produces: `TrafficStore.Collect() ([]TrafficDelta, []string)` and scoped reset methods

- [ ] **Step 1: Write failing TCP bridge test against a real `net.Listener`**

The fake SOCKS server must assert exact no-auth negotiation and request bytes,
reply success, exchange literal payloads `upload` and `download`, and verify
the counter reports 6 uploaded and 8 downloaded bytes.

- [ ] **Step 2: Run TCP test and confirm RED**

Run: `go test ./internal/mieru -run TestBridgeTCPCountsOnlyPayload -v`

- [ ] **Step 3: Implement no-auth negotiation and TCP copy**

Use two copy loops with counting writers. Do not count method negotiation,
request bytes, or response bytes. Close both halves deterministically.

- [ ] **Step 4: Write and run failing UDP bridge test**

The fake SOCKS server returns a UDP bind address and echoes one RFC 1928
datagram. Assert Mieru packet-over-stream framing is preserved while counters
contain only the literal UDP payload lengths.

- [ ] **Step 5: Implement UDP associate and scoped traffic resets**

Use Mieru's public packet-over-stream adapter and SOCKS UDP forwarding helper
inside `internal/mieru`. Ensure reset uses atomic swap so collected pre-reset
deltas never reappear.

- [ ] **Step 6: Run all internal Mieru tests under the race detector**

Run: `go test -race -count=1 ./internal/mieru`

- [ ] **Step 7: Commit**

```text
feat(mieru): bridge tcp and udp traffic through xray
```

### Task 4: Embedded server instances and multi-inbound manager

**Files:**
- Create: `internal/mieru/server.go`
- Create: `internal/mieru/instance.go`
- Create: `internal/mieru/manager.go`
- Create: `internal/mieru/manager_test.go`
- Create: `internal/mieru/platform_linux.go`
- Create: `internal/mieru/platform_other.go`
- Create: `internal/mieru/platform_other_test.go`

**Interfaces:**
- Produces: narrow `serverAPI` interface matching Store/Start/Accept/Stop
- Produces: `Manager.Ensure(InstanceConfig) error`, `Remove(int)`, `Reconcile([]InstanceConfig)`, `StopAll()`
- Produces: `Manager.CollectTraffic() ([]TrafficDelta, []string)`
- Produces: `Manager.ResetClient`, `ResetInbound`, `ResetAll`
- Produces: `GetManager() *Manager`

- [ ] **Step 1: Write failing lifecycle tests with a fake `serverAPI`**

Cover two simultaneous inbound IDs, unchanged fingerprint no-op, changed user
rollover, removed user connection closure, inbound removal, and StopAll.

- [ ] **Step 2: Run tests and confirm RED**

Run: `go test ./internal/mieru -run 'Manager|Instance' -v`

- [ ] **Step 3: Implement instance accept loop and manager reconciliation**

Extract username only via an internal adapter around upstream `UserContext`.
Keep active connections indexed by username. Mieru v3.36.0 server replacement
closes existing TCP connections and UDP associations; revoked users are also
closed.

- [ ] **Step 4: Add platform behavior**

Linux constructs the official server. Other platforms return
`ErrUnsupportedPlatform` before binding. The test asserts exact typed error use
with `errors.Is`, not only error presence.

- [ ] **Step 5: Run package tests and race test**

Run: `go test -race -count=1 ./internal/mieru`

- [ ] **Step 6: Commit**

```text
feat(mieru): manage embedded multi-inbound servers
```

### Task 5: Service desired state, Runtime lifecycle, and cron traffic collection

**Files:**
- Create: `internal/web/service/inbound_mieru.go`
- Create: `internal/web/service/inbound_mieru_test.go`
- Modify: `internal/web/runtime/local.go`
- Modify: `internal/web/runtime/remote.go`
- Modify: `internal/web/runtime/remote_test.go`
- Create: `internal/web/job/mieru_job.go`
- Create: `internal/web/job/mieru_job_test.go`
- Modify: `internal/web/web.go`
- Modify: `internal/web/cadence_test.go`

**Interfaces:**
- Produces: `InboundService.DesiredMieruInstances() ([]mieru.InstanceConfig, error)`
- Produces: `MieruJob.Run()`
- Consumes: existing `Runtime` methods; no new remote endpoint is introduced

- [ ] **Step 1: Write failing desired-state tests**

Seed enabled, disabled, depleted, expired, local, and node-owned Mieru rows.
Assert only enabled local rows and usable clients become desired instances.

- [ ] **Step 2: Write failing Runtime transition tests**

Assert AddInbound adds the Xray bridge before `Manager.Ensure`; DelInbound stops
Mieru before deleting the bridge; protocol transitions perform both halves; a
failed Ensure rolls the bridge back.

- [ ] **Step 3: Run and confirm RED**

Run: `go test ./internal/web/service ./internal/web/runtime ./internal/web/job -run Mieru -v`

- [ ] **Step 4: Implement service, local Runtime dispatch, and job**

The job emits only `xray.ClientTraffic` deltas. It passes no inbound totals to
`AddTraffic`, because Xray meters the bridge tag. Merge online emails and active
tags through `RefreshLocalOnlineClients`.

- [ ] **Step 5: Schedule startup reconciliation and shutdown**

Add `cadenceMieru = "@every 5s"`, run once immediately, and call
`mieru.GetManager().StopAll()` during server shutdown after traffic collection.

- [ ] **Step 6: Run focused and full Go tests**

Run: `go test ./internal/web/service ./internal/web/runtime ./internal/web/job ./internal/web`

- [ ] **Step 7: Commit**

```text
feat(mieru): integrate runtime and traffic lifecycle
```

### Task 6: Port conflicts and backend validation

**Files:**
- Modify: `internal/web/service/port_conflict.go`
- Modify: `internal/web/service/port_conflict_test.go`
- Modify: `internal/web/entity/check_valid.go`
- Modify: `internal/web/entity/check_valid_test.go`
- Modify: `internal/database/model/model_test.go`

**Interfaces:**
- Produces: transport-aware multi-port occupancy for Mieru bindings
- Consumes: `mieru.ExpandBindings`

- [ ] **Step 1: Write failing conflict tests**

Cover TCP/TCP conflict, UDP/UDP conflict, TCP/UDP coexistence, a collision in
the middle of a range, same-node enforcement, and different-node coexistence.

- [ ] **Step 2: Run and confirm RED**

Run: `go test ./internal/web/service ./internal/web/entity -run 'Mieru|PortConflict'`

- [ ] **Step 3: Implement binding-aware validation and conflict expansion**

Normalize `Inbound.Port` from the first binding before persistence. Reject
empty bindings, duplicate binding members, invalid ranges, and unsupported
transport names before transaction commit.

- [ ] **Step 4: Run relevant suites**

Run: `go test ./internal/database/model ./internal/web/entity ./internal/web/service`

- [ ] **Step 5: Commit**

```text
feat(mieru): validate bindings and port conflicts
```

### Task 7: Client mutations, quota revocation, and reset propagation

**Files:**
- Modify: `internal/web/runtime/local.go`
- Modify: `internal/web/service/client.go`
- Modify: `internal/web/service/client_inbound_apply.go`
- Modify: `internal/web/service/inbound_traffic.go`
- Create: `internal/web/service/inbound_mieru_client_test.go`
- Create: `internal/web/service/inbound_mieru_reset_test.go`

**Interfaces:**
- Consumes: existing `Runtime.AddClient`, `UpdateUser`, `DeleteUser`, and reset methods
- Produces: Mieru-aware local implementations that reconcile or clear manager state

- [ ] **Step 1: Write failing client mutation tests**

Assert generated password defaults, add/update/delete reconciliation, password
change connection revocation, disable/expiry/depletion revocation, and no Xray
native user API calls for Mieru.

- [ ] **Step 2: Write failing reset tests**

Accumulate pending bytes, reset client/inbound/all through `Runtime`, collect,
and assert zero pre-reset bytes. Add new bytes and assert only post-reset values.

- [ ] **Step 3: Run and confirm RED**

Run: `go test ./internal/web/runtime ./internal/web/service -run Mieru -v`

- [ ] **Step 4: Implement Mieru client defaults and Runtime dispatch**

Generate a 24-byte URL-safe random password when empty. Reconcile the full
inbound after a client mutation so the embedded server user set and DB remain
consistent.

- [ ] **Step 5: Implement scoped reset calls and run suites**

Run: `go test -race ./internal/mieru ./internal/web/runtime ./internal/web/service`

- [ ] **Step 6: Commit**

```text
feat(mieru): enforce client limits and resets
```

### Task 8: Share links and subscription output

**Files:**
- Create: `internal/mieru/link.go`
- Create: `internal/mieru/link_test.go`
- Modify: `internal/sub/service.go`
- Create: `internal/sub/service_mieru_test.go`
- Modify: `internal/sub/json_service.go`
- Modify: `internal/sub/json_service_test.go`
- Modify: `internal/sub/clash_service_test.go`

**Interfaces:**
- Produces: `mieru.BuildShareLinks(ShareConfig) ([]string, error)`
- Produces: `SubService.genMieruLink(*model.Inbound, model.Client) []string`

- [ ] **Step 1: Write failing upstream-compatible link round-trip test**

Build one `mierus://` link with TCP 443 and UDP 20000-20002, parse it through
Mieru's official URL parser inside `internal/mieru`, and assert username,
password, host, MTU, traffic pattern, and both bindings exactly.

- [ ] **Step 2: Run and confirm RED**

Run: `go test ./internal/mieru ./internal/sub -run Mieru -v`

- [ ] **Step 3: Implement link generation and raw subscription fan-out**

Use the existing share-address resolver and remark template. Emit one link per
client and endpoint. Never log or place passwords outside the URL output.

- [ ] **Step 4: Add explicit JSON and Clash omission tests**

Xray JSON and Clash output must omit Mieru while retaining supported proxies
and must not fail the profile. Raw links remain available to Mieru clients.

- [ ] **Step 5: Run subscription suite**

Run: `go test ./internal/sub`

- [ ] **Step 6: Commit**

```text
feat(mieru): add share links and subscriptions
```

### Task 9: Frontend schemas, defaults, and inbound form

**Files:**
- Create: `frontend/src/schemas/protocols/inbound/mieru.ts`
- Modify: `frontend/src/schemas/protocols/inbound/index.ts`
- Modify: `frontend/src/schemas/primitives/protocol.ts`
- Modify: `frontend/src/lib/xray/inbound-defaults.ts`
- Modify: `frontend/src/lib/xray/inbound-form-adapter.ts`
- Modify: `frontend/src/lib/xray/protocol-capabilities.ts`
- Create: `frontend/src/pages/inbounds/form/protocols/mieru.tsx`
- Modify: `frontend/src/pages/inbounds/form/protocols/index.ts`
- Modify: `frontend/src/pages/inbounds/form/InboundFormModal.tsx`
- Create: `frontend/src/test/mieru-inbound-form.test.tsx`
- Modify: `frontend/src/test/inbound-form-adapter.test.ts`

**Interfaces:**
- Produces: `MieruClientSchema`, `MieruPortBindingSchema`, `MieruInboundSettingsSchema`
- Produces: `createDefaultMieruInboundSettings()` and `createDefaultMieruClient()`

- [ ] **Step 1: Write failing schema/default/adapter tests**

Assert one default TCP binding, canonical port propagation, empty stream and
sniffing output, 1..64 byte identity validation, and no outbound field.

- [ ] **Step 2: Run and confirm RED**

Run: `cd frontend && npx vitest run src/test/inbound-form-adapter.test.ts src/test/mieru-inbound-form.test.tsx`

- [ ] **Step 3: Implement strict schemas and defaults**

Use a discriminated union member with protocol `mieru`. Keep all inferred types
from Zod. Add Mieru to the multi-user protocol set.

- [ ] **Step 4: Implement Ant Design binding editor**

Use `Form.List` for bindings with a TCP/UDP Select and mutually exclusive port
or range input. Add MTU, mandatory user hint, and collapsed traffic-pattern
advanced input. Hide transport, security, and sniffing tabs.

- [ ] **Step 5: Run frontend focused tests and typecheck**

Run: `cd frontend && npm run typecheck && npx vitest run src/test/inbound-form-adapter.test.ts src/test/mieru-inbound-form.test.tsx`

- [ ] **Step 6: Commit**

```text
feat(mieru): add inbound configuration form
```

### Task 10: Frontend client, QR, and share-link integration

**Files:**
- Modify: `frontend/src/schemas/client.ts`
- Modify: `frontend/src/pages/clients/ClientFormModal.tsx`
- Modify: `frontend/src/pages/clients/BulkAttachInboundsModal.tsx`
- Modify: `frontend/src/pages/clients/BulkDetachInboundsModal.tsx`
- Modify: `frontend/src/lib/xray/inbound-link.ts`
- Modify: `frontend/src/lib/xray/link-label.tsx`
- Modify: `frontend/src/pages/inbounds/list/helpers.ts`
- Create: `frontend/src/test/mieru-clients-link.test.ts`
- Modify: `frontend/src/test/client-form-flow.test.tsx`

**Interfaces:**
- Produces: browser-side `mierus://` generation matching backend output
- Produces: Mieru password field and generator in client edit flows

- [ ] **Step 1: Write failing link fan-out test**

Use two clients and two bindings. Assert two links, encoded credentials,
repeated `port`/`protocol` query pairs, MTU, and profile remark.

- [ ] **Step 2: Write failing client form flow test**

Selecting a Mieru inbound must reveal the password field, generate a non-empty
password, and preserve it through submit without displaying MTProto fields.

- [ ] **Step 3: Run and confirm RED**

Run: `cd frontend && npx vitest run src/test/mieru-clients-link.test.ts src/test/client-form-flow.test.tsx`

- [ ] **Step 4: Implement link and client UI integration**

Add `mieru` labels and colors, multi-user eligibility, form projection, QR and
export support. Keep the serialized query compatible with the upstream parser.

- [ ] **Step 5: Run frontend tests**

Run: `cd frontend && npm test`

- [ ] **Step 6: Commit**

```text
feat(mieru): integrate clients and share links
```

### Task 11: Localization, generated contracts, and user documentation

**Files:**
- Modify: `internal/web/translation/en-US.json`
- Modify: `internal/web/translation/ar-EG.json`
- Modify: `internal/web/translation/es-ES.json`
- Modify: `internal/web/translation/fa-IR.json`
- Modify: `internal/web/translation/id-ID.json`
- Modify: `internal/web/translation/ja-JP.json`
- Modify: `internal/web/translation/pt-BR.json`
- Modify: `internal/web/translation/ru-RU.json`
- Modify: `internal/web/translation/tr-TR.json`
- Modify: `internal/web/translation/uk-UA.json`
- Modify: `internal/web/translation/vi-VN.json`
- Modify: `internal/web/translation/zh-CN.json`
- Modify: `internal/web/translation/zh-TW.json`
- Regenerate: `frontend/src/generated/examples.ts`
- Regenerate: `frontend/src/generated/schemas.ts`
- Regenerate: `frontend/src/generated/types.ts`
- Regenerate: `frontend/src/generated/zod.ts`
- Regenerate: `frontend/public/openapi.json`
- Modify: `docs/content/docs/en/config/inbounds.mdx`
- Modify: `docs/content/docs/zh/config/inbounds.mdx`

**Interfaces:**
- Consumes: Go protocol enum and frontend schemas

- [ ] **Step 1: Add referenced localization keys to all locales**

Keys cover protocol name, port bindings, transport, range, MTU, user-hint mode,
traffic pattern, password, and unsupported-local-platform error presentation.

- [ ] **Step 2: Run dead-key and missing-key tests**

Run: `cd frontend && npx vitest run src/test/i18n-dead-keys.test.ts`

- [ ] **Step 3: Regenerate schemas and OpenAPI**

Run: `cd frontend && npm run gen`

- [ ] **Step 4: Document Linux support and routing behavior**

Document that Mieru always enters Xray routing by tag, supports multiple
bindings, and uses the normal outbound/balancer page for egress selection.

- [ ] **Step 5: Run generated-file checks**

Run: `git diff --exit-code -- frontend/src/generated frontend/public/openapi.json` only after rerunning the generator from a clean index comparison; inspect intentional generated changes before staging.

- [ ] **Step 6: Commit**

```text
docs(mieru): document protocol and generated contracts
```

### Task 12: Integration, mutation review, and full verification

**Files:**
- Create: `internal/mieru/integration_linux_test.go`
- Modify: any files above only to fix failures with a reproducing test first

**Interfaces:**
- Verifies all produced interfaces end to end

- [ ] **Step 1: Add Linux TCP and UDP embedded integration tests**

Start a real Mieru server/client pair with an in-process SOCKS target. Assert
TCP echo, UDP echo, username attribution, and exact payload counters. Skip only
when `runtime.GOOS != "linux"`.

Also establish live TCP and UDP sessions, call `Server.Stop()`, and record that
v3.36.0 closes both rather than draining them. Verify the dependency's exported
version against the pinned runtime version before server startup.

- [ ] **Step 2: Run focused race and integration suites**

Run: `go test -race -count=1 ./internal/mieru ./internal/web/runtime ./internal/web/job ./internal/web/service ./internal/sub`

- [ ] **Step 3: Run complete Go verification on Windows-equivalent commands**

Run: create the ignored `internal/web/dist/.gitkeep`, then
`go test -shuffle=on -count=1 ./...`, `golangci-lint run`, and `go build ./...`.

- [ ] **Step 4: Run complete frontend verification**

Run: `cd frontend && npm run gen && npm run lint && npm run typecheck && npm test && npm run build && npm run build-storybook`

- [ ] **Step 5: Review requirements and mutation coverage**

Check every spec heading against a test or verified runtime path. Mentally
mutate transport choice, tag, username, reset scope, TCP/UDP direction, and
platform guard and identify the exact test that fails for each mutation.

- [ ] **Step 6: Inspect final diff and status**

Run: `git status --short && git diff --check && git diff --stat && git log --oneline --decorate -15`

- [ ] **Step 7: Commit final integration fixes**

```text
test(mieru): verify embedded protocol integration
```

## Self-review

- Spec coverage: configuration, multi-inbound manager, Linux platform gate,
  Xray routing bridge, TCP/UDP, traffic, quota, expiry, reset, online state,
  nodes, links, frontend, localization, and verification each map to a task.
- Placeholder scan: no TBD, TODO, or unspecified implementation step remains.
- Type consistency: `InstanceConfig`, `BridgeEndpoint`, `TrafficDelta`, Manager,
  and Runtime consumers use the same names across tasks.
- Isolation: upstream Mieru imports are contained under `internal/mieru`.
- Double-count guard: Task 5 emits client deltas only; Xray owns inbound totals.
