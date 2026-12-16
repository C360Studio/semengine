# Proposal: refuse-unsafe-ack-policies

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e79e4d6d611c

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
booting. NATS does not let a consumer change its ack policy, so the operator must also replace the durable consumer, in
this order (the READMEs give each step in full):

1. Remove `ack_policy` from the port, or set `explicit`.
2. Check `deliver_policy`. By default the replacement reads the stream from the beginning: graph-ingest can then apply
   older inputs late and bring back removed facts, and objectstore stores bodies again and republishes their
   references. With `new` it skips everything already in the stream, unread messages included.
3. Check the stream's retention, the messages the old consumer has not finished, and whether publishers are stopped.
4. With `interest` retention, stop. Deleting the consumer also deletes the messages it has not finished, and messages
   published before the replacement exists can be lost. Make a second, unread consumer to keep both, or accept the loss.
5. Delete the old consumer and start the component.

None of the six consumers read (semsource, semconnect, semteams, semboids, semmachina, bbops) sets either value on
such a port.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A deployment that sets `all` or `none` stops booting** (recommended). The owner decided this on 2026-12-16, on both
  issues. The other option, a warning, leaves messages being lost.
- **The operator replaces the old consumer by hand; the engine does not** (recommended). The cost: five steps, and on an
  `interest` stream an operator who skips the fourth loses unfinished messages (`notes/probe-interest.md`). The other
  option, the engine deleting it at start, would lose them or read the stream again without asking anyone.

## Impact

Code: the input check in `processor/graph-ingest/config.go` and in `storage/objectstore/component.go`, and tests.
Docs: both READMEs, `storage/objectstore/doc.go`, the objectstore row of `docs/admission-ledger.yaml`.
Not here: #1041 (`by_start_time`), #1042 (unknown policy names), and what the port format accepts elsewhere.
