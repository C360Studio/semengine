# Proposal: refuse-unsupported-consumer-policies

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:d2da6991bf21

Revised after the judge's No at `sha256:c500a9c176f2`:
<https://github.com/C360Studio/semengine/pull/1077#issuecomment-7917901730>

Track: `design` (a port value the offline check accepts today is refused; adds one Requirement each to
`component-registration` and `transport-client`). Closes #1041; closes #1042 if the second decision below stands.
Milestone `v0.1.0-alpha.19`. No gate file changes.

## Why

A JetStream consumer can be asked to start reading at a point in time: `deliver_policy: by_start_time`. The port format
accepts that value, and so does `natsclient`, but nothing in the engine carries the time itself. Both probed setup paths
failed to create a consumer with `by_start_time` (error 10094, `notes/probe.md`, nats-server v2.15.3), and #1041
reproduced the start failure in graph-ingest and objectstore: a configuration passes the offline check and cannot
start. The probed failure is also reported as temporary, and a stream the call was asked to create is left behind.

Separately, `natsclient` turns any policy name it does not know into its default: a misspelled `new` replays the
whole stream, a misspelled ack policy becomes `explicit` (#1042, run in `notes/probe.md`). Component configuration
already refuses unknown names; a Go caller building `natsclient.StreamConsumerConfig` gets no such check.

## What changes

- The port format refuses `deliver_policy: by_start_time`, so the offline check and component construction name the
  port, the field and the value. Graph-ingest, objectstore and the rule processor all read ports this way.
- `natsclient`'s three consumer entry points (`ConsumeStreamWithConfig`, `ConsumeStreamWithConfigContexts`,
  `ConsumeInternalStreamWithConfig`) refuse a delivery policy other than `all`, `last`, `last_per_subject` or `new`,
  and an ack policy other than `explicit`, `none` or `all`, before creating a stream or a consumer. The existing
  conversion is the check: it returns an error classed as invalid input naming the field and the value instead of
  substituting a default. An empty value keeps its default (`all`, `explicit`).
- The `StreamConsumerConfig` doc comment lists the accepted names.

## Who is affected

Both probed setup paths failed to create a consumer with `by_start_time` (error 10094, `notes/probe.md`). An
operator who has it in a configuration file now sees the error from the offline check instead of at start; the port
check covers outputs too, where the value was read by nothing. A Go caller passing a misspelled
policy name, which today silently gets the default, now gets an error at setup. Five consumers' trees were read
(semsource, semconnect, semteams, semboids, semmachina): none uses `by_start_time`, and every policy name they pass is
one the new check accepts. The judge also read bbops at `848414a8`: it uses `all`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse `by_start_time`; do not add a start time** (recommended). Supporting it would add a time field to the port
  format and to `StreamConsumerConfig` that no caller here or in the consumers read would set. The other option is
  that new surface, end to end, with its live test.
- **One change closes both #1041 and #1042** (recommended). The `natsclient` half of #1041 is the same check as #1042,
  at the same three entry points and in the same conversion (`natsclient/stream.go`); split, #1042 would rewrite what
  this change adds. The other option: this change refuses only `by_start_time` in `natsclient`, and #1042 follows as
  its own pull request.

## Impact

Code: `component/port_codec.go`, `natsclient/stream.go`, and tests in `component`, `composition` and `natsclient`.
Docs: none outside the `StreamConsumerConfig` doc comment; no README names `by_start_time`.
Not here: replacing a consumer that exists, and any other value the port format accepts.
