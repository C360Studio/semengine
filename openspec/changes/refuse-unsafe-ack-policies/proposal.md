# Proposal: refuse-unsafe-ack-policies

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:6d5f123e7393

Track: `design` (adds one Requirement each to `graph-ingest-recovery` and `object-store`). Closes #1039 and #1040.
Milestone `v0.1.0-alpha.18`; no other pull request of it is open. No gate file changes.

## Why

graph-ingest and objectstore promise that a message they have not finished with is delivered again. Both finish
messages one by one, possibly out of order. A JetStream input can be configured so the server does not work that way:

- `ack_policy: all` makes one acknowledgement cover every earlier message. A message still being written, or waiting
  for its retry, is then lost as soon as a later one succeeds.
- `ack_policy: none` makes the server treat a message as finished on delivery. Any failure or restart loses it.

Both settings are accepted today, by the offline check and at start, with no warning. The rule processor already
refuses them.

## What changes

- graph-ingest and objectstore refuse `all` and `none` on every JetStream input, when the component is built and in
  the offline check. The message names the port and the policy and says to use `explicit` or leave the setting out.
- Leaving `ack_policy` out, or writing `explicit`, works as before. objectstore's core NATS inputs do not change.
- Each component's README and specification state the rule.

## What an existing configuration must change

A deployment that sets neither value changes nothing. One that sets `all` or `none` on one of these inputs stops
booting. Its operator takes three steps, in this order:

1. Remove `ack_policy` from the port, or set `explicit`.
2. Check the port's `deliver_policy`, and whether reading the stream again is acceptable. By default the replacement
   consumer reads everything the stream still holds, from the beginning:
   - graph-ingest skips, for each entity, only the input it applied last. Older inputs can be applied late and bring
     back facts that were removed since.
   - objectstore stores each body again under a new key and publishes its reference again.
3. Delete that input's durable consumer on the server, once. NATS does not let a consumer change its ack policy, so
   without this the next start fails with `ack policy can not be updated` (`notes/probe.md`).

None of the six consumers read (semsource, semconnect, semteams, semboids, semmachina, bbops) sets either value on
such a port.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A deployment that sets `all` or `none` stops booting** (recommended). The owner decided this on 2026-12-16, on both
  issues. The other option, a warning, leaves messages being lost.
- **The operator deletes the old consumer by hand; the engine does not** (recommended). Deleting it makes the stream be
  read again, which can bring back removed facts and stores bodies twice, so it should be someone's choice. The READMEs
  give the warning, then the step. The other option, the engine deleting it at start, does that unasked.

## Impact

Code: the input check in `processor/graph-ingest/config.go` and in `storage/objectstore/component.go`, and tests.
Docs: both READMEs, `storage/objectstore/doc.go`, the objectstore row of `docs/admission-ledger.yaml`.
Not here: #1041 (`by_start_time`), #1042 (unknown policy names in `natsclient`), and what the port format accepts for
other components.
