[English](./README.md) | [中文](./README.zh_CN.md) | [العربية](./README.ar_EG.md) | [Español](./README.es_ES.md) | [فارسی](./README.fa_IR.md) | [Русский](./README.ru_RU.md) | [Türkçe](./README.tr_TR.md)

# 3X-UI Fork: Mieru Inbound and Traffic Enhancements

This fork follows [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) and adds an embedded Mieru inbound, enhanced traffic visibility, and inbound traffic multipliers.

> [!WARNING]
> This is a pre-release feature branch intended for testing. Mieru support described here has not been merged into the upstream 3x-ui project.

## What This Fork Adds

| Capability | Upstream 3x-ui | This fork |
|---|---|---|
| Mieru inbound | Not available | Embedded Mieru v3 server |
| Mieru transport | — | TCP and UDP, individual ports and port ranges |
| Mieru clients | — | Multiple users with enable/disable, quota, expiry, and traffic reset support |
| Mieru traffic | — | Per-client upload/download counters and online status |
| Per-client routing | — | Route clients sharing one Mieru inbound through different Xray outbounds |
| Destination visibility | — | Approximate per-client domain/IP traffic, independent of the Xray access log |
| Mieru sharing | — | `mierus://` links plus official mieru ClientConfig JSON |
| Traffic multiplier | Not available | Configurable weighted traffic accounting per inbound |

## Embedded Mieru Inbound

- Embeds and pins the Mieru server library at **v3.36.0** so runtime behavior does not change because of an unreviewed dependency update.
- Runs Mieru inside the panel process on Linux; no separate `mita` service or configuration file is required.
- Supports TCP and UDP bindings, single ports, port ranges, custom listen addresses, MTU, traffic patterns, and the user-hint requirement.
- Supports multiple clients. A 3x-ui client email is used as the Mieru username, together with its Mieru password.
- Forwards accepted connections through an authenticated loopback SOCKS bridge. The Mieru username is preserved as the Xray routing user, so clients on one inbound can select different outbounds with `user` rules.
- Integrates with existing client quota, expiry, enable/disable, traffic reset, online-state, and upload/download accounting workflows.

## Destination Traffic for Mieru

This fork can show the domains or IP addresses accessed by each Mieru client without enabling the Xray access log.

- TCP targets are recorded after Xray accepts the proxied connection.
- UDP targets are extracted from client SOCKS UDP datagrams and deduplicated within each session.
- Observations are attributed by client and inbound, preventing traffic from being mixed when one client belongs to multiple Mieru inbounds.
- The existing 5-minute buckets, traffic multiplier, and retention/compaction system are reused.

Destination byte values are estimates: traffic deltas are distributed among recently active targets. A domain is shown only when the client sends a domain name; otherwise the destination is recorded as an IP address.

## Share Links and Subscriptions

- Client copy/QR actions and the standard raw subscription can emit official `mierus://` links.
- Subscriptions that contain an enabled Mieru client expose `/mieru/{subId}` on the subscription page. It returns a complete JSON configuration accepted by the official `mieru apply config` command, including all matching Mieru profiles and the published custom share address.
- The existing `/json/` endpoint remains Xray-only, and Mieru entries remain omitted from Clash/Mihomo output. The new Mieru endpoint does not change either format's schema.
- Existing non-Mieru subscription formats retain their upstream behavior.

## Inbound Traffic Multiplier

- Adds a Traffic Multiplier field to Add Inbound and Edit Inbound.
- The default is `1`, preserving upstream accounting behavior.
- A multiplier of `2` bills inbound upload and download as twice the actual usage.
- Per-client usage, remaining quota, quota enforcement, destination traffic, and remote-node synchronization use weighted counters.
- Subscription links remain unchanged; displayed usage and remaining quota use weighted client counters.

## Compatibility and Limitations

- The embedded Mieru runtime is supported on Linux only.
- Use a Mieru **v3** client. Mieru major protocol versions are not compatible with each other.
- NekoBox plugin application version `2.2.0` does not identify the bundled Mieru core version; check the downloaded APK filename or release tag.
- Put client-specific `user` rules before broader rules for the same inbound because Xray applies the first matching routing rule.
- Changing a Mieru inbound restarts that embedded inbound. Existing sessions may briefly disconnect.
- Treat builds and releases from this branch as pre-release software until field testing is complete.

## Installation

Use a Mieru-tagged pre-release from this fork's [GitHub Releases](https://github.com/byang37/3x-ui/releases). Do not use the upstream stable installer when testing the features documented on this page.

## Upstream Reference

Based on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui). All features not listed above retain their upstream behavior unless a release note states otherwise.
