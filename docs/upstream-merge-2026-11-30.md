# Upstream merge — 2026-11-30

Baseline: fork `d65be7a8`, upstream `15feed9e`. Upstream architecture and fixes take precedence; fork features are retained through explicit integration.

## Feature retention

- Inbound traffic multiplier: database field, normalization, weighted inbound/client accounting, quota counters, remote-node wire fields and synchronization, forms and cloning. Node adoption now uses upstream's `nodeInboundConfigUpdates`; cloning now uses `buildClonePayload`.
- Client destination traffic: access-log parser/cursor, attribution, persistence and retention compaction, query API, React query/modal and translations. Collection runs once after upstream confirms the traffic sample commit, including a pending sample processed while Xray is stopped. Shutdown flushing and the hourly compaction job remain registered.
- Fork installation and update sources: retain `byang37/3x-ui` while adopting upstream release-pinned scripts, checksum validation and migrations.
- Upstream READMEs restored alongside fork feature documentation. Generated API artifacts regenerated from merged definitions; removed mock service worker follows upstream.
- New upstream Slovak locale receives English fallback text for fork-only keys. Existing fork translations remain.

## Verification

- Go project build: `go build ./...` passed.
- Frontend production build, TypeScript typecheck and lint passed using Node 26.
- Frontend destination modal/query, cloning, inbound snapshots and locale checks: 5 files, 29 tests passed.
- Full frontend unit/component run: 2,191 tests passed and 4 failed because upstream lint guard tests parsed Windows drive letters as line numbers. Fixed the three test files to parse `:line:column:`; all 10 tests in those files then passed, followed by lint and typecheck. Storybook browser tests were not completed.
- Go destination/multiplier tests passed in service, job, controller and web packages.
- Broader Go database, controller, job, web and service subpackage tests passed. The service suite recorded 2,698 passing test/subtest events; its only failing cases were the two upstream Windows socket checks described below.
- Installer/updater/menu scripts passed Git Bash syntax checks.

## Known limitations

- `TestUnbindableSockets` TCP/UDP port-occupation checks fail on this Windows host. The identical two cases also fail on an untouched checkout of upstream `15feed9e`.
- Existing fork behavior: when access logs cannot attribute a destination and Xray samples omit the inbound ID, unknown-destination billed bytes can use multiplier 1. This merge preserves that behavior; it does not claim to correct it. Actual quota accounting remains separately weighted.
- Destination byte attribution remains an estimate based on recent connections, not exact per-destination packet accounting. No live production deployment was performed.
