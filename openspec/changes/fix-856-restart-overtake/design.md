# Design: fix-856-restart-overtake

## Context

After a restart, graph-ingest can acknowledge input N of entity E as a redelivery without applying it. The probe
(`notes/probe.md`) shows an input the stopped process held unsettled comes back only after `AckWait`, while N+1, never
delivered, comes at once; a negative acknowledgement sent while the pull is still open reorders the same way. N+1
applies and stamps the applied-sequence record, a high-water mark per (entity, stream)
(`processor/graph-ingest/keyed_ingest.go:51-89`, `covers` at `:87-89`). The record then covers N, and `applyIngest`
acknowledges N unapplied (`keyed_ingest.go:274-289`).

The stream lane already orders sets by statement time, not stream position. `graph.ReplaceBySource`
(`graph/helpers.go:37-90`) replaces a stored (subject, predicate, source) set whole, keeps every key the arrival does
not carry, and skips a set whose latest `Timestamp` is before the stored set's; equal times apply (`:66`). A statement
with no time takes the envelope's `CreatedAt` (`processor/graph-ingest/statement_metadata.go:60-96`). So applying N
after N+1 is already safe for every set, except in three ways:

1. A set with the same time in N and N+1: N, applied last, wins (`helpers.go:66`).
2. Message type and storage reference come from the last input applied with no stale set
   (`entity_writes.go:243-247`).
3. An absent key is born from whatever arrives (`entity_writes.go:179-201`), so an old input could re-create an entity
   deleted since.

Dropping N is more than these three cases need. Other writers of ENTITY_STATES (mutation create, reconcile, append,
delete; in-process create and hierarchy containers) all go through `entity_writes.go`'s seam (`:37-49`); none reads or
writes the record. The import lane is the stream lane with `importLane` set and uses the same guard.

## Goals / Non-Goals

Goals: an input delivered after a newer input of its entity was applied still contributes every set no newer input
superseded, after a restart or within one process; an exact redelivery still changes nothing.

Non-Goals: changing delivery order on the server; storing #853's in-memory set (it cannot be written when the KV is
what failed, and stream sequences are stream-wide, so a gap in one entity's record does not show a missing input);
changing ENTITY_STATES' or the record's format; the mutation lanes' rules.

## Decisions

### D1. What a covered input does

- A (recommended): **apply it late.** `covers` is unchanged; a covered input is applied with three limits: a set
  applies only when strictly newer than the stored set of its key, the input never takes message type or storage
  reference, and it never births (an absent entity drops it as today). It does not move the record. An exact
  redelivery has every set equal in time, so nothing is written (`entity_writes.go:239-241`). Cost: one entity read per
  late input where a drop read none. graph-ingest drops a late input's equal-time sets before calling
  `ReplaceBySource`, so the exported `graph` API is unchanged.
- B: **stamp each (predicate, source) set with the stream position that wrote it**, applying an older input only to
  sets with a lower stamp. Exact for equal times. Cost: stored state per set. On the entity it is a field every reader
  decodes and a per-set version beside "The revision is the only fence" (`graph-entity-writes`); in the record bucket
  the 16-byte value becomes one entry per set, written on every apply, read on every input, and a format change that
  "A stored record that cannot be decoded is refused" must cover.
- C: **a per-entity list of applied sequences.** No bound (sequences are stream-wide and cannot be compacted), and it
  still needs A's three limits. Rejected.
- D: **do nothing beyond #853.** Keeps the restart loss and weakens `docs/contract.md`'s disk-stream row. Rejected.

Under A the record answers only "is this input older than the newest applied?", which limits ties, entity fields and
birth; it no longer decides whether an input applies. Adopter seam: no Go signature changes; producers see fuller
entities; a dashboard reading `redeliveries_dropped_total` sees it fall (D2).

### D2. Metrics

- A (recommended): add `semengine_graph_ingest_late_inputs_total`; `redeliveries_dropped_total` keeps counting inputs
  still dropped (a late input on an absent entity). A late input's equal-time sets are not counted on
  `stale_sets_total`: they are what a redelivery looks like. Strictly older sets are counted, as today.
- B: count late inputs on `redeliveries_dropped_total`; its name would then be false. Rejected.

## Spec deltas

`graph-ingest-recovery`: ADDED "An input older than the newest applied is applied late", replacing REMOVED "A
redelivery within one generation is dropped" (both scenarios carry over); MODIFIED "Recovery on a file stream is
redelivery" (a scenario for a newer input applied first after a restart) and "A recreated or restored stream can be
mistaken for a redelivery" (such an input is applied late, not dropped). `graph-entity-writes`: ADDED "A late stream
input fills only what newer inputs left".

## Risks / Trade-offs

Declared, not fixed:

- **Equal times from older inputs**: two inputs both older than the newest applied give one (predicate, source) the
  same time; the stored one wins even if it is the older. B would fix it.
- **A mutation with an older time**: an applied input whose acknowledgement was lost is redelivered after a mutation
  rewrote one of its sets under the same source with an older time; the redelivery's set now wins. Today it is
  dropped. It needs a lost acknowledgement and such a mutation inside one `AckWait`.
- **Message type and storage reference** follow the newest applied input with no stale set, not stream order exactly.
- **Producer clocks** decide which set wins, as they already do for inputs that arrive in order.

## Migration Plan

No stored format changes; deploys over existing buckets. Merges after #853 (milestone order #830 -> #856); this branch
takes #853 by merging `origin/main` and its deltas are rewritten against #853's archived Requirements then. Shared
files: `keyed_ingest.go`, `metrics.go`, `README.md`, `docs/contract.md`. #854 (#842) edits `docs/contract.md` after
this. If #761 (nats.go 1.56.0) merges first, the probe is run again.

## Proving tests

1. **Restart test, seen to fail on today's code**, beside `TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck`
   (`settlement_integration_test.go:220`): the first helper receives N (predicate P) and pauses before applying; the
   test kills it and publishes N+1 (predicate Q); the second helper applies N+1, then N arrives. E holds P and Q, its
   message type is N+1's, and nothing was dropped as a redelivery.
2. **Generated check** in graph-ingest (precedent `graph/write_rules_prop_test.go`): any delivery order of generated
   inputs with distinct times per set gives the entity that in-order application gives; seed and checks recorded.
3. **Unit tests**: exact redelivery (revision unchanged), late input on a deleted entity (dropped, counted), equal-time
   tie (stored kept), message type kept.

## Open Questions

1. Accept equal-time ties between older inputs as a declared limit (D1-A), or pay for per-set stamps (D1-B)?
   Recommended: A; a producer rarely gives one (predicate, source) the same time in two different inputs.
2. What happens to #853's wait? (a) Recommended: **#853 stops before its code and this change closes #830 too**:
   apply-late fixes the in-process case the same way (#853's own test, all three predicates present and nothing
   dropped, passes here), with no parked inputs and no unbounded set. (b) #853 lands as judged; this change removes the
   wait in a second pull request. (c) Keep the wait as defence in depth. (a) changes another lane's plan and the
   milestone order, so it is the coordinator's and the owner's (or a judge's) call.
3. Accept the declared mutation case in Risks? Recommended: yes.
