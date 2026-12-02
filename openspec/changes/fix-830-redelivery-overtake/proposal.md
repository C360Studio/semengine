# Proposal: fix-830-redelivery-overtake

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:0b78ba6f6212

Track: `quick`. No spec Requirement is added and one capability changes: two existing Requirements of
`graph-ingest-recovery` are modified. Closes #830.

## Why

On graph-ingest's stream lane, input N for entity E fails with a retryable error and is negatively acknowledged.
Input N+1 for E, queued on the same lane, applies and stamps the applied-sequence record at N+1. When N comes back,
the record covers it, so it is acknowledged as a redelivery and counted in `redeliveries_dropped_total`, though it was
never applied: every (predicate, source) set N carried and N+1 did not is lost, with no error.

## What changes

- Each lane keeps, per entity, stream and generation, the sequences of inputs it sent back unapplied. Every path that
  sends one back adds to it: the three `Retry` returns of `applyIngest` (guard read, entity write, and the stamp
  failure after the write), an interrupted application, the pool's panic recovery, and a held input. The set never
  evicts. Its memory is the inputs outstanding on the consumer plus any entries whose input never returns (decision
  3), which have no fixed bound and are cleared only by a restart; the code states this. It is marked
  `// shortcut:` for removal once an input is safe to apply in any order (#856).
- Before the delivery helper runs, the lane checks the set in memory. An input above the lowest sequence kept is
  held: not applied, negatively acknowledged with a requested delay of the consumer's `AckWait` (30 s by default)
  through `SettleDeliveryWithRetry` and `DelayedDeliveryRetry`, logged, and counted in
  `semengine_graph_ingest_inputs_held_total`. Held inputs keep their place: once N settles, N+2 waits for N+1.
- A sequence leaves when its input is applied, dropped as an actual redelivery, or terminated, or when it is sent back
  on its last delivery (`MaxDeliver`). The task 2.1 probe showed, at nats.go v1.55.0 with nats-server v2.15.3 and the
  pinned image, that such an input is delivered no more, gets a max-deliveries advisory that `MAX_DELIVERY_EVENTS`
  records, and stops counting against `MaxAckPending`.
- A held input that reaches its last delivery is parked the same way although it never failed itself: with the default
  `MaxDeliver` of 3, after two holds. The failed input is retried at once (no delay), so a failure that outlasts its
  deliveries parks it too. This change turns a silent drop into a recorded park; it does not save the input.
- Not promised: the order held inputs come back in, the time until any is applied, that the server honours the delay.
- The guarantee lasts while one process runs. The two Requirements, `docs/contract.md`'s file-stream row and the
  README say so; #856 is the restart defect.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Hold later inputs behind an unsettled one, held ones included** (recommended), over retrying in place (stalls the
  lane) or applying the failed input late (`entity_writes.go:244-246` gives the entity the older message type and
  storage reference).
- **Request a delay of `AckWait` per hold** (recommended) over an immediate redelivery, which can use up a held
  input's deliveries before the input it waits for returns. A request, not a deadline or a latency bound.
- **An entry whose input never returns is a declared limitation, repaired by restart** (recommended). This happens if
  the stream's limits remove the waiting message, or the server counts a last delivery the process never received.
  Every later input of that entity is then held and parked, each one counted and recorded, until the process
  restarts. The alternative drops the entry after three `AckWait`s unseen, with an ERROR line and a count; but a
  broker outage both creates entries (the KV fails) and keeps inputs from returning, so it would drop entries, and
  reopen #830's loss, exactly after outages.
- **Declare the restart limitation and fix it in #856** (recommended) over a stored set, which cannot be written
  when the KV is what failed.

## Impact

`processor/graph-ingest/keyed_ingest.go`, `metrics.go`, `README.md` and their tests; `docs/contract.md`; the
`graph-ingest-recovery` spec. One counter; no exported Go surface changes. #823 stays separate.
