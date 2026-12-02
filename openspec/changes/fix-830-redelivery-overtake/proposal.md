# Proposal: fix-830-redelivery-overtake

Approved-by:

Track: `quick`. No spec Requirement is added and one capability changes: one existing Requirement of
`graph-ingest-recovery` is modified. Closes #830.

## Why

On graph-ingest's stream lane, input N for entity E fails with a retryable error (a KV timeout, compare-and-set
conflicts, a failed applied-sequence read or write) and is negatively acknowledged. Input N+1 for E, already queued
on the same lane, applies and stamps the applied-sequence record at N+1. When N comes back, the record covers it, so
it is acknowledged as a redelivery and counted in `redeliveries_dropped_total`. N was never applied: every
(predicate, source) set it carried and N+1 did not is lost, with no error. An input whose application was interrupted
(left unsettled for redelivery) is lost the same way. `docs/contract.md` promises that on a stream on disk "the final
state is the same as if each was applied once".

## What changes

- When an input's application ends without applying it or settling it for good (a retry, or an interruption), its
  lane remembers it as unsettled for its entity, stream and generation. A later input of that entity, stream and
  generation on the lane is not applied while it waits: it is negatively acknowledged with a delay (decision 2),
  logged, and counted in a new counter, `semengine_graph_ingest_inputs_held_total`.
- The hold ends when the unsettled input is applied, dropped as an actual redelivery, or terminated, or when its
  failed delivery was its last (`MaxDeliver`): the server then parks it, which is recorded in `MAX_DELIVERY_EVENTS`,
  so the inputs behind it go on.
- A held input whose own delivery is its last is parked the same way: declared, never dropped silently.
- The `graph-ingest-recovery` Requirement "A redelivery within one generation is dropped" gains the rule and its
  scenarios; the graph-ingest README's guard paragraph and metrics table say so. `docs/contract.md` is unchanged:
  this makes its line true.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Hold later inputs behind an unsettled one** (recommended). The alternatives: (b) retry the failed input in place
  on its lane until it applies, which blocks every entity on the lane during an outage and still needs a bound, after
  which the overtaking returns; (c) remember the failed sequence so the guard lets it through, and apply it after
  N+1, which drops no input but applies them out of order (a set with equal timestamps, and the entity's message type
  and storage reference, take the older input's values). Shrinking the guard to what the per-set timestamp order does
  not already protect, which the issue mentions, is a larger design and not part of this change.
- **A held input comes back after the consumer's `AckWait`** (recommended, 30 s by default) over immediately. A
  retried input comes back at once, but an interrupted one only after `AckWait`; an immediate return can use up a held
  input's deliveries before the input it waits for is back, and park it. The cost is up to `AckWait` of added latency
  for that entity, only after a failure.

## Not in this change

The hold is in memory. After a process restart, inputs left unacknowledged are delivered again in an order the server
does not promise; if N+1 comes back before N, N is still dropped. This is true on `main` today without any failure
(Stop negatively acknowledges every queued input). A task files it as its own issue.

## Impact

`processor/graph-ingest/keyed_ingest.go`, `metrics.go`, `README.md` and their tests; the `graph-ingest-recovery`
spec. One counter added; no exported Go surface changes.
