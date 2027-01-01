# Proposal: metrics-host-861

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:9a53d150974b

Track: `quick`: changes one existing requirement of one capability (`service-lifecycle`) and adds none.
Closes #861. Milestone `v0.1.0-beta.4`.

## Why

The metrics listener always accepts connections on every network address, without authentication. Its configuration has
`port` and `path` and no host (`service/metrics.go:55-58`), and the bind is `:port` (`metric/handler.go:145`, `:163`).
boxbotix/bbops runs on operators' laptops, so it turns the metrics service off rather than expose it. The main listener
got its setting, `http_host`, in #1014.

## What changes

- The `metrics` configuration takes an optional `host`, the IP address the metrics listener binds, IPv4 or IPv6. Absent
  or empty, the listener binds every address, as today (owner decision of 2026-12-25 on #861).
- A value that is not an IP address, `null` included, is refused when the service is built, before anything starts,
  with an error that names `host`. These are the rules `http_host` has.
- The setting applies whether the service manager serves the metrics, the normal case, or the service runs on its own.
- The documents that say the metrics listener has no such setting state it and its default.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The key is `host`, beside `port` and `path`.** Recommended: it is the name the issue gives, and this service's keys
  carry no prefix. Other option: `http_host`, the service manager's spelling.
- **The health listener gets no host setting.** It is the optional second listener a program starts for container
  probes, and a probe usually calls from outside the container, so a loopback address would defeat it. It serves only
  health answers, no consumer in our inventory calls it, and its function has no room for a host without a second
  exported function. It keeps binding every address, as its documents already say. Other option: add that function now;
  it can also be added later without breaking anyone.
- **No new function in the `metric` package.** A program that builds the metrics server itself can already choose the
  address by passing its own listener to `StartWithListener`; the `metric` README will say so. Other option: a second
  constructor that takes a host.

## Impact

`service/metrics.go` and its tests, `service/README.md`, `service/doc.go`, `service/service_manager_http.go` (a
comment), `metric/README.md`, `docs/boot.md`, the `service-lifecycle` spec and the `service` row of
`docs/admission-ledger.yaml`. No exported signature changes, and no configuration that works today changes meaning:
`host` is refused today as an unknown key. Not here: a loopback default, authentication on `/metrics`, and the profiling
listener.

The change will touch no gate file. PR #1240 (#933, `natsclient` and `config`) is open and may edit
`docs/admission-ledger.yaml` or `docs/boot.md` too; whichever merges second merges `main`.
