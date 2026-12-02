# Design: fix-856-restart-overtake

## Context

After a restart, graph-ingest can acknowledge input N of entity E as a redelivery without applying it. The probe
(`notes/probe.md`) shows an input the stopped process held unsettled comes back only after `AckWait`, while N+1, never
delivered, comes at once; a negative acknowledgement sent while the pull is still open reorders the same way. N+1
applies and stamps the applied-sequence record, a high-water mark per (entity, stream)
(`processor/graph-ingest/keyed_ingest.go:51-89`, `covers` at `:87-89`; memory and durable tiers both decide through
it, `:419-449`). The record then covers N, and `applyIngest` acknowledges N unapplied (`:274-289`).

The stream lane already orders sets by statement time, not stream position. `graph.ReplaceBySource`
(`graph/helpers.go:37-90`) replaces a stored (subject, predicate, source) set whole, keeps every key the arrival does
not carry, and skips a set whose latest `Timestamp` is before the stored set's; equal times apply (`:66`), as the owner
ruled ("equal timestamps apply in arrival order", #98 via #91 comment 6036308354; ADR-110 Q4). A statement with no
time takes the envelope's `CreatedAt` (`statement_metadata.go:60-96`), which a redelivery carries unchanged. So
applying N after N+1 is already safe for every set, except where:

1. a set has the same time in N and N+1: N, arriving last, wins (`helpers.go:66`);
2. message type and storage reference come from the last input applied with no stale set (`entity_writes.go:243-247`);
3. an absent key is born from whatever arrives (`entity_writes.go:179-201`), and with hierarchy inference on,
   `mergeEntityOnLane` writes container entities before the write when the key is absent (`ingest.go:500-518`).

Other ENTITY_STATES writers (mutation create, reconcile, append, delete; in-process create and containers) go through
`entity_writes.go`'s seam (`:37-49`); none reads or writes the record. The import lane is the stream lane with
`importLane` set. The record is the applied-sequence guard ADR-111 keeps (ADR-072, `111-durable-execution-primitive.md:116`).

## Goals / Non-Goals

Goals: an input delivered after a newer input of its entity was applied still contributes every set no newer input
superseded, after a restart or within one process; an exact redelivery leaves the statements unchanged.

Non-Goals: changing server delivery order; storing #853's in-memory set (it cannot be written when the KV is what
failed, and stream sequences are stream-wide, so a gap in one entity's record does not show a missing input);
changing ENTITY_STATES' or the record's format; the mutation lanes' rules.

## Decisions

### D1. What a covered input does

- A (recommended): **apply it late.** `covers` is unchanged and now means "late", not "drop". A late input first reads
  the key; when the entity is absent it is dropped and counted as today, before any hierarchy inference. Otherwise each
  set applies only when strictly newer than the stored set of its key; it never takes message type or storage
  reference; it moves neither the record nor the readiness time (`recordApplied`, `keyed_ingest.go:339`). An exact
  redelivery on a profiled entity writes nothing (`entity_writes.go:239-241`). This **narrows the #98 ruling** for
  late inputs only: an equal-time set of a late input keeps the stored set. ADR-072's guard is kept, with a changed
  effect. Cost: one entity read per late input where a drop read none; `ReplaceBySource` is unchanged (graph-ingest
  removes a late input's equal-time sets before calling it).
- B: **apply it late under the ruling as it stands** (equal times apply). Keeps #98 whole; every exact redelivery
  then rewrites the entity, raising its revision and waking every follower (the cost ADR-110 Q4 declares for a
  re-arrival), after each restart for up to `MaxAckPending` inputs.
- C: **stamp each set with the stream position that wrote it.** Exact for ties. Adds a per-set version beside "The
  revision is the only fence", or turns the 16-byte record into one entry per set, read and written on every input.
- D: **a per-entity list of applied sequences.** Unbounded (sequences are stream-wide), and still needs A's limits.
- E: **nothing beyond #853.** Keeps the restart loss.

Adopter seam: no Go signature changes; producers see fuller entities; `redeliveries_dropped_total` falls (D2).

### D2. Metrics

- A (recommended): add `semengine_graph_ingest_late_inputs_total`; `redeliveries_dropped_total` keeps counting inputs
  still dropped. A late input's equal-time sets are not counted on `stale_sets_total`; strictly older ones are.
- B: count late inputs as dropped redeliveries; the name would be false.

## Spec deltas

`graph-ingest-recovery`: ADDED "An input older than the newest applied is applied late", replacing REMOVED "A
redelivery within one generation is dropped"; MODIFIED "Recovery on a file stream is redelivery" (restart overtake
scenario; declared limits) and "A recreated or restored stream can be mistaken for a redelivery". `graph-entity-writes`:
ADDED "A late stream input fills only what newer inputs left"; MODIFIED "Timestamp orders a replace", "A set not applied
is counted" and "A message whose every set is skipped writes nothing", each excepting a late input.

## Risks / Trade-offs

Declared, not fixed (each needs a restart or a failure plus the named condition):

- **Equal times among older inputs**: the stored set wins even if older. C would fix it.
- **A mutation with an older time**: a redelivered, already-applied input overwrites a later mutation of the same set
  under the same source that carries an older time. Today it is dropped.
- **A deleted fact returns**: N (carrying P) is held by a killed process; N+1 applies; a mutation deletes E; N+2
  re-creates E; N then finds E present and stores P. Today N is dropped.
- **Birth-time stamps follow the first input applied**: the indexing profile (permanent, `ingest.go:341-366`) and the
  hierarchy statements' time. Message type follows the newest applied input with no stale set.
- **An unprofiled entity**: a late input none of whose sets applies still stamps the profile, as any message does.
- **Producer clocks** decide which set wins, as they already do in order.

## Migration Plan

No stored format changes. Order with #853 follows Open Question 2. Under (a), this PR also closes #830 and #853's
deltas are never archived; under (b) or (c), this branch takes #853 by merging `origin/main` and its deltas are
rewritten against #853's archived Requirements. Shared files: `keyed_ingest.go`, `metrics.go`, `README.md`,
`docs/contract.md`. #854 (#842) edits `docs/contract.md` after this. If #761 (nats.go 1.56.0) merges first, the probe
is run again.

## Proving tests

1. **Restart test, seen to fail on today's code**, beside `TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck`
   (`settlement_integration_test.go:220`): the first helper receives N (P) and pauses before applying; the test kills
   it and publishes N+1 (Q); the second helper applies N+1, then N. E holds P and Q, its message type is N+1's,
   `late_inputs_total` rose by one (so a run where N came back first fails), nothing was dropped as a redelivery.
2. **Generated check**: any delivery order of generated inputs with distinct times per set leaves the same
   (predicate, source) sets as in-order application; birth-time stamps and message type are outside the oracle.
3. **Unit tests**, hierarchy inference on: exact redelivery (revision unchanged), late input on a deleted entity
   (dropped, counted, no container written), equal-time tie (stored kept), message type kept.

## Open Questions

1. D1-A narrows an owner ruling (#98) for late inputs. **Answered by the owner** (2026-12-02, relayed on PR #857
   comment 7350049275): "Accept narrowing for late inputs (recommended)". A late input's equal-time set keeps the
   stored one; the ruling stands for every other input.
2. What happens to #853's wait? (a) #853 stops before its code and this change closes #830 too; (b) #853 lands as
   judged and this change removes the wait; (c) keep the wait. **Answered by the owner, conditionally** (same
   comment): "(a) after a Fable read of #857 (recommended)". If the Fable read backs applying late inputs, (a) holds:
   this pull request also closes #830 and takes #853's still-valid pieces (the restart and contract docs, and any
   probe evidence it needs); if not, #853 resumes as judged and this change follows (b) or (c) at the judge's ruling.
3. Accept the declared limits in Risks? Recommended: yes. Open: for the Fable read, then the proposal judge.
