# Proposal: fix-830-redelivery-overtake

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:ac5869ed8c3c

Track: `quick`. No spec Requirement is added and one capability changes: two existing Requirements of
`graph-ingest-recovery` are modified. Closes #830.

## Why

On graph-ingest's stream lane, input N for entity E fails with a retryable error (a KV timeout, compare-and-set
conflicts, a failed applied-sequence read or write) and is negatively acknowledged. Input N+1 for E, already queued
on the same lane, applies and stamps the applied-sequence record at N+1. When N comes back, the record covers it, so
it is acknowledged as a redelivery and counted in `redeliveries_dropped_total`. N was never applied: every
(predicate, source) set it carried and N+1 did not is lost, with no error. An input whose application was interrupted
(left unsettled for redelivery) is lost the same way.

## What changes

- Each lane keeps, per entity, stream and generation, the sequences of inputs it sent back without applying them: a
  failed or interrupted application, or an input held by this rule. An input whose sequence is above the lowest one
  kept is held: not applied, negatively acknowledged with a requested redelivery delay of the consumer's `AckWait`
  (natsclient's existing `DelayedDeliveryRetry`; 30 s is graph-ingest's default), logged, and counted in a new
  counter, `semengine_graph_ingest_inputs_held_total`. A held input keeps its place, so once N settles, N+2 cannot be
  applied before a still-held N+1.
- A sequence leaves the lane's set when its input is applied, dropped as an actual redelivery, or terminated, or when
  it was sent back on its last delivery (`MaxDeliver`). That last rule relies on the server delivering such an input
  no more and publishing its max-deliveries advisory, which the `MAX_DELIVERY_EVENTS` stream records; a probe at the
  pinned nats.go v1.55.0 and nats-server v2.15.3 must show both before the rule is written (task 2.1), and a different
  result stops the change for a new ruling. A held input on its last delivery ends the same way.
- Not promised: the order in which held inputs arrive again, the time until any input is applied, or that the server
  honours the requested delay. A nil return from a negative acknowledgement proves the local call only.
- The new guarantee lasts while one graph-ingest process runs: the set is in memory. The `graph-ingest-recovery`
  Requirements "A redelivery within one generation is dropped" and "Recovery on a file stream is redelivery" say so,
  and so do `docs/contract.md`'s file-stream row and the graph-ingest README (decision 3).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Hold later inputs behind an unsettled one, held ones included** (recommended). The alternatives: (b) retry the
  failed input in place, which blocks every entity on the lane during an outage and still needs a bound, after which
  the overtaking returns; (c) let the failed sequence through the guard and apply it after N+1, which applies inputs
  out of order (a set with equal timestamps, and the entity's message type and storage reference, take the older
  input's values).
- **Request a redelivery delay of `AckWait` per hold** (recommended) over an immediate redelivery, which can use up a
  held input's deliveries before the input it waits for is back (an interrupted input returns only once its
  `AckWait` runs out). The delay is a request to the server, not a deadline or a latency bound.
- **Declare the restart limitation and fix it separately** (recommended) over a durable record of unapplied
  sequences in this change. After a restart, inputs left unacknowledged are delivered again in an order the server
  does not promise; if N+1 is applied before N arrives, N is dropped. This is true on `main` today without any
  failure, since Stop negatively acknowledges every queued input. The spec and `docs/contract.md` state it, and the
  change does not complete until its defect issue is filed and linked (task 2.5).

## Impact

`processor/graph-ingest/keyed_ingest.go`, `metrics.go`, `README.md` and their tests; `docs/contract.md`; the
`graph-ingest-recovery` spec. One counter added; no exported Go surface changes. #823 (a producer-visible
applied-through signal) stays separate.
