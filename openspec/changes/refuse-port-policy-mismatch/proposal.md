# Proposal: refuse-port-policy-mismatch

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:f5f4562d83e8

Track: `design` (adds two Requirements to `config-loading`). Closes #1118. Milestone `v0.1.0-alpha.22`. **Breaking.**
No gate file changes.

## Why

A JetStream port in the configuration can set its stream's `retention`, `storage`, `replicas`, `retention_days` and
`max_size_gb`. When the `streams` section has an entry for that stream, the entry replaces all five and nothing says so.
Every bounded stream needs such an entry, so for those streams the port's values never take effect. A port that says
`retention: "workqueue"` gets a `limits` stream, where an acknowledged message stays until age or size removes it.

The owner decided on 2026-12-25 (#1118) to refuse the configuration when the two do not match, and that a field the port
sets and the entry leaves out must not pass silently either.

## What changes

- `Config.Validate`, the offline check and `EnsureStreams` refuse a configuration in which a port sets one of the five
  fields and the stream's declaration has another value or none. One error lists every such field with its component,
  port, stream and both values. Nothing is created.
- `retention_days` is compared with `max_age` and `max_size_gb` with `max_bytes`, as amounts: 2 days equals `48h`.
- A port that sets none of the five is not affected, and the entry may set fields the port does not.
- `config/README.md` says that the `streams` entry decides, that a port may only repeat it, and names all five fields.

## Who breaks

Read on 2026-12-25 at the commits in `design.md`: semsource, semconnect, semteams, semboids, semmachina and bbops. **No
JetStream port in their configuration files sets any of the five fields**, so none of them breaks. semconnect sets three
in Go code, on a stream it creates itself; this check does not read that. Configurations kept elsewhere could not be read.

An operator who is refused has two ways out:

- **Keep the declared stream policy:** remove the conflicting field from the port, as the error says.
- **Get what the port says:** write the value in the `streams` entry. Change the stream declaration only where operator
  overrides are allowed: the framework's `MAX_DELIVERY_EVENTS` stream refuses an entry. Archival streams remain
  unlimited in age and size, whatever the entry says. If the stream already exists with another `retention` or
  `storage`, boot then fails and names the difference; `config/README.md` says how to change it, and draining and
  creating the stream again deletes the messages left in it. A shorter `max_age` or smaller `max_bytes` is applied at
  boot and deletes what is outside it. `replicas` applies only when the stream is created.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A port that spells out a default is refused too when the entry leaves the field out** (recommended). For example, the
  port says `limits` and the entry says nothing. A new stream would match, but an omitted value is never compared with a
  stream that already exists, so the port's word could still be untrue. The other option accepts it.
- **Input ports are checked as well as output ports** (recommended). An input port accepts the same five fields and they
  do nothing today. It is refused when this configuration declares its stream and the values do not match; when it does
  not declare the stream, there is nothing to compare and the port passes, as today. The other option checks outputs only.
- **The rule also holds where another declaration wins** (recommended): a port that names one of the framework's own
  streams, such as `LOGS`, and two output ports that share a stream with no entry, possible only for an archival stream.
  There the first port by component name decides today, in silence. The other option covers the `streams` section only.

## Impact

Code: `config/stream_bounds.go` and tests; one test in `composition`. Docs: `config/README.md`, `config/doc.go`, the
comments in `component/port_jetstream.go`, the `config` row of `docs/admission-ledger.yaml`. No new exported name.
