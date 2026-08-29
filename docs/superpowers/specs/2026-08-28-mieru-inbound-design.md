# Mieru Inbound Integration Design

## Status

Approved on 2026-08-28. This document records the architecture agreed for a
general-purpose Mieru inbound in 3x-ui, including complete traffic management
and multi-node operation.

## Goals

- Add `mieru` as a first-class inbound protocol managed by 3x-ui.
- Support multiple independent Mieru inbounds on one Linux node.
- Route every Mieru connection through the existing Xray routing, outbound, and
  balancer configuration without coupling outbound selection to the inbound.
- Reuse the existing client, quota, expiry, reset, online, and node traffic
  management pipelines.
- Keep upstream Mieru-specific code under `internal/mieru` so future 3x-ui
  upstream merges remain localized.
- Allow a Windows panel to manage Mieru on remote Linux nodes while rejecting
  local Windows Mieru runtime clearly.

## Non-goals

- Running Mieru directly on Windows in v1.
- Adding Mieru as an Xray-native protocol.
- Adding an outbound selector to the Mieru inbound form.
- Maintaining a separate quota database or traffic synchronization protocol.
- Forking or patching the upstream Mieru project.

## Dependency and compatibility

The implementation embeds the official server API from
`github.com/enfein/mieru/v3` at `v3.36.0`. Only `internal/mieru` may import
Mieru packages. The rest of 3x-ui consumes project-owned configuration,
traffic, and manager interfaces.

The module requirement is pinned to exactly `v3.36.0`, and Linux runtime
startup verifies the upstream `version.AppVersion` is exactly `3.36.0`. A
dependency upgrade must therefore update the pin, runtime guard, lifecycle
tests, and this compatibility record together.

The upstream server lifecycle is `NewServer`, `Store`, `Start`, `Accept`, and
`Stop`. `Accept` returns a connection implementing `UserContext` and a parsed
SOCKS5 request. The API rejects a native Mieru egress configuration, so 3x-ui
forwards the accepted request to an internal Xray SOCKS inbound.

## Configuration model

`model.Mieru` has the wire value `"mieru"`. A Mieru inbound continues to use
the existing `model.Inbound` database row:

- `Listen` is the public bind address.
- `Port` is the canonical display port and equals the first concrete port in
  the first binding.
- `Tag` is the logical inbound routing tag.
- `Settings` stores the Mieru-specific settings below.
- `StreamSettings` and `Sniffing` are empty because Mieru is not served by
  Xray.

The settings JSON is:

```json
{
  "clients": [
    {
      "email": "alice",
      "password": "generated-password",
      "enable": true,
      "totalGB": 0,
      "expiryTime": 0,
      "reset": 0
    }
  ],
  "portBindings": [
    { "port": 443, "protocol": "TCP" },
    { "portRange": "20000-20010", "protocol": "UDP" }
  ],
  "mtu": 1400,
  "trafficPattern": "",
  "userHintIsMandatory": false
}
```

`trafficPattern` is the Base64 protobuf representation defined by Mieru. An
empty string means the upstream default. The backend validates and decodes it
before storing or starting an inbound.

`portBindings` is authoritative. Every port and every member of a range is
included in conflict detection with transport awareness. `Inbound.Port` exists
for existing list, API, and sorting surfaces and must be normalized from the
first binding.

## Client identity

The existing `model.Client` fields are reused without a database migration:

- `Email` is the Mieru username and the stable traffic identity.
- `Password` is the Mieru password.
- `Enable`, `TotalGB`, `ExpiryTime`, reset fields, and global client records keep
  their existing meanings.

Mieru usernames and passwords must each contain 1 through 64 bytes. A new
Mieru client receives a cryptographically random URL-safe password. Disabled,
expired, and depleted clients are omitted from the desired server config.

## Runtime architecture

`internal/mieru` contains the complete protocol runtime:

- `config.go` parses project settings and builds the upstream server config.
- `bridge_registry.go` allocates node-local loopback SOCKS bridge endpoints.
- `bridge.go` performs SOCKS5 negotiation and dispatches TCP or UDP forwarding.
- `bridge_tcp.go` relays stream payload and counts upload/download bytes.
- `bridge_udp.go` relays packet-over-stream Mieru UDP through Xray SOCKS UDP
  associate and counts application payload bytes.
- `traffic.go` owns atomic deltas, active sessions, and online snapshots.
- `instance.go` owns one upstream server, accept loop, and connections.
- `manager.go` reconciles multiple desired instances and exposes traffic/reset
  operations.
- `platform_linux.go` enables the runtime and `platform_other.go` returns the
  unsupported-platform error.

One global manager owns a map keyed by inbound ID. Each instance has a separate
upstream server, configuration fingerprint, accept loop, connection registry,
and counters.

## Xray bridge and routing

Mieru inbounds are omitted from native Xray inbound generation. For every
enabled local Mieru inbound, config generation injects an internal Xray SOCKS
inbound with these properties:

- listen on `127.0.0.1` only;
- enable TCP and UDP;
- use a node-local port allocated by the Mieru bridge registry;
- use the original Mieru inbound tag unchanged;
- expose no inbound-level outbound choice.

Because the injected SOCKS inbound carries the original logical tag, existing
Xray routing rules, balancers, and default outbound behavior apply without
special Mieru routing fields.

Bridge endpoints are runtime-local and are not persisted in `Settings` or
copied between nodes. The registry returns the same endpoint for an inbound
during one process lifetime. Startup config generation and runtime mutation use
the same registry. A restart may allocate a new internal port because both the
Xray config and Mieru manager are rebuilt together.

Enable ordering is bridge first, Mieru listener second. Disable ordering is
Mieru listener first, bridge second. If Mieru startup fails after an Xray bridge
was added, the runtime removes that bridge before returning the error.

## SOCKS forwarding

For TCP CONNECT, the bridge:

1. connects to the internal Xray SOCKS endpoint;
2. completes no-auth SOCKS5 method negotiation;
3. writes the parsed request returned by Mieru;
4. forwards the Xray SOCKS response to the Mieru client;
5. relays both payload directions until closure.

For UDP ASSOCIATE, the bridge:

1. negotiates the Xray SOCKS control connection;
2. sends the UDP associate request and validates the response;
3. opens a local UDP socket for the Xray relay endpoint;
4. exchanges RFC 1928 UDP datagrams over Mieru packet-over-stream framing;
5. keeps the TCP control connection alive until the association closes.

Only application payload is counted. Mieru encryption, Mieru framing, SOCKS
handshakes, and SOCKS UDP headers are excluded.

## Lifecycle and updates

The manager compares desired and running fingerprints:

- unchanged instances remain running;
- listener, binding, MTU, traffic-pattern, or user-set changes create a new
  server and stop accepting on the old server;
- Mieru v3.36.0 `Server.Stop()` closes existing TCP connections and UDP
  associations rather than draining them, so a changed instance briefly
  disconnects its active clients;
- deleting or disabling an inbound closes all active connections;
- disabling, expiring, depleting, deleting, renaming, or changing the password
  of a client closes that client's active connections immediately.

The runtime integration handles protocol transitions in both directions. A
Mieru-to-Xray-native transition stops Mieru and replaces the bridge with the
native inbound. An Xray-native-to-Mieru transition removes the native inbound,
adds the bridge, then starts Mieru.

All state-changing inbound and client operations continue through
`internal/web/runtime.Runtime`. Remote nodes receive the existing inbound and
client API mutations; their local runtime applies the Mieru behavior.

## Traffic, quota, reset, and online state

The accepted connection's `UserContext.UserName()` identifies the existing
client. Counters are keyed by inbound ID and username. Upload is client-to-Xray
payload; download is Xray-to-client payload.

A Mieru cron job runs at the existing traffic cadence. It:

1. reconciles enabled local Mieru inbounds;
2. atomically collects per-client traffic deltas;
3. submits client deltas to `InboundService.AddTraffic`;
4. leaves inbound totals to the injected Xray inbound, preventing double
   counting;
5. merges Mieru online users through `RefreshLocalOnlineClients`.

The existing database remains authoritative for quota, expiry, reset periods,
traffic multiplier, and node aggregation. The manager does not duplicate quota
decisions. Once the service disables or omits a user, reconciliation closes the
user's active sessions.

Manual client, inbound, and global resets call the existing Runtime reset
methods. The local Mieru adapter atomically clears pending deltas for the same
scope so pre-reset bytes cannot be written back after the database reset.

On graceful shutdown, pending counters are collected before instances stop.
A hard process crash may lose at most one collection interval, matching the
existing polling architecture.

## Share links and subscriptions

Mieru links use the upstream human-readable `mierus://` format. One link is
generated per client and public address. The link contains the username,
password, profile name, MTU, traffic pattern, and every configured port binding.
The existing share-address strategy chooses the advertised host.

Raw subscription, client QR output, inbound QR output, and export-all-links
include Mieru. Xray JSON and Clash subscriptions omit Mieru while retaining
supported entries; both omissions are explicit and tested.

## Frontend

The inbound form adds Mieru protocol fields for bindings, MTU, user-hint mode,
and advanced traffic-pattern text. It does not show Xray transport, security,
sniffing, or outbound selection fields.

The existing client forms display and generate the Mieru password when any
Mieru inbound is selected. Mieru participates in multi-user attach/detach,
client tables, QR/share links, traffic display, quota, expiry, and reset flows.

All new English keys are added to every embedded locale file. Generated schemas
and OpenAPI output are regenerated rather than hand-edited.

## Error handling and observability

- Invalid settings, bindings, traffic patterns, usernames, and passwords are
  rejected before database commit.
- Local non-Linux start returns a typed unsupported-platform error mentioning
  that remote Linux nodes remain supported.
- Listener, bridge, SOCKS negotiation, and relay failures include inbound ID,
  tag, and client identity where available, without logging passwords.
- Expected connection-close errors are debug-level; start and reconcile errors
  are warnings.
- Mieru's upstream global log formatter is not used as an application logging
  channel; 3x-ui logs only at its project-owned boundaries.

## Testing strategy

- Unit tests cover settings validation, binding expansion, bridge allocation,
  SOCKS negotiation, TCP/UDP byte accounting, traffic reset races, lifecycle
  diffs, and platform guards.
- Service tests cover conflict detection, Xray bridge injection, Runtime
  dispatch, quota-driven user removal, traffic integration, and node payloads.
- Subscription and frontend tests cover `mierus://` round trips, client fan-out,
  form adapters, defaults, capabilities, and validation.
- Linux integration tests start real embedded Mieru client/server pairs against
  a controlled SOCKS endpoint for TCP and UDP. They are skipped on non-Linux.
- The final gate is generated-file freshness, Go/frontend lint, typecheck, all
  tests, frontend build, Go build, and Storybook build.

## Merge isolation

Protocol mechanics remain in `internal/mieru`. Existing project files receive
only the narrow registration, dispatch, configuration injection, schema, form,
and localization changes required to expose the feature. No unrelated
refactoring is included.
