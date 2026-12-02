# Design: fix-856-restart-overtake

## Context

graph-ingest stamps an applied-sequence record per (entity, stream) after the entity write commits
(`processor/graph-ingest/keyed_ingest.go:325-334`), a high-water mark (`:51-89`, `covers` at `:87-89`; memory and
durable tiers decide through it, `:419-449`). An input the record covers is acknowledged unapplied (`:274-289`). After
a restart (#856) the probe (`notes/probe.md`) shows an input the stopped process held unsettled returns only after
`AckWait`, while a newer one it never received comes at once; a negative acknowledgement sent while the pull is open
reorders the same way. Within one process (#830) a failed input, sent back with no delay (`keyed_ingest.go:214-215`),
returns after a newer one applied. Either way the older input is dropped and its sets lost.

The stream lane already orders sets by statement time, not stream position. `graph.ReplaceBySource`
(`graph/helpers.go:37-90`) replaces a stored (subject, predicate, source) set whole, keeps keys the arrival does not
carry, and skips a set whose latest `Timestamp` is before the stored set's; equal times apply (`:66`), as the owner
ruled (#98, #91 comment 6036308354; ADR-110 Q4). A statement with no time takes the envelope's `CreatedAt`
(`statement_metadata.go:60-96`), which a redelivery carries unchanged. Applying an older input late is already safe for
every set, except where: a set has the same time in both (the later arrival wins, `helpers.go:66`); message type and
storage reference come from the last input applied with no stale set, a storage reference only when non-nil
(`entity_writes.go:243-247`); an absent key is born from whatever arrives (`:179-201`), with containers written first
when hierarchy inference is on (`ingest.go:500-518`).

Other ENTITY_STATES writers (mutation create, reconcile, append, delete; in-process create and containers) go through
`entity_writes.go`'s seam (`:37-49`); none touches the record. A reconcile with an empty desired set clears a source's
statements of a predicate (`:354-359`). The import lane is the stream lane with `importLane` set. The record is the
guard ADR-111 keeps (ADR-072, `111-durable-execution-primitive.md:116`).

## Goals / Non-Goals

Goals: an older input delivered after a newer one of its entity applied still contributes every set no newer input
superseded, after a restart or within one process; the newest applied input coming back changes nothing.

Non-Goals: server delivery order; storing an in-memory set of sent-back inputs (it cannot be written when the KV is
what failed, and stream sequences are stream-wide); changing a stored format; the mutation lanes' rules; an input
parked after three immediate retries in an outage (#859).

## Decisions

### D1. What a covered input does

- A (recommended): **drop it when its sequence equals the record's, apply it late when below.** Equal: the newest
  applied input, known applied; dropped and counted as today, reading nothing. Below: the entity is read first; absent,
  it is dropped and counted, before any hierarchy inference; present, each set applies only when strictly newer than
  the stored set of its key; it never takes message type or storage reference; it moves neither the record nor the
  readiness time (`recordApplied`, `keyed_ingest.go:339`). This narrows #98 for late inputs (owner-accepted, OQ1).
  Cost: one entity read per late input. `ReplaceBySource` is unchanged; graph-ingest removes a late input's
  equal-time sets before calling it.
- B: **apply every covered input late**, the equal sequence included. Ordinary redeliveries then take the late path
  and its limits, and `late_inputs_total` counts them.
- C: **apply late under the ruling as it stands** (equal times apply): every exact redelivery rewrites the entity.
- D: **stamp each set with the stream position that wrote it.** Exact for ties; a per-set version beside "The revision
  is the only fence", or a record entry per set read and written on every input.
- E: **hold later inputs behind a sent-back one in memory** (#853): parks inputs that never failed, has no bound,
  and does not survive a restart.

Adopter seam: no Go signature changes; producers see fuller entities; dashboards gain `late_inputs_total`.

### D2. Metrics

- A (recommended): add `semengine_graph_ingest_late_inputs_total`; `redeliveries_dropped_total` keeps counting
  equal-sequence drops and late inputs on an absent entity. A late input's equal-time sets are not counted on
  `stale_sets_total`; strictly older ones are.
- B: count late inputs as dropped redeliveries; the name would be false.

## Spec deltas

`graph-ingest-recovery`: ADDED "An input older than the newest applied is applied late", replacing REMOVED "A
redelivery within one generation is dropped"; MODIFIED "Recovery on a file stream is redelivery" and "A recreated or
restored stream can be mistaken for a redelivery". `graph-entity-writes`: ADDED "A late stream input fills only what
newer inputs left"; MODIFIED "Timestamp orders a replace", "A set not applied is counted", "A message whose every set
is skipped writes nothing", each excepting a late input.

## Risks / Trade-offs

Declared, not fixed. Each needs a restart or a failure plus the named condition, and none touches the newest input:

- **Equal times among older inputs**: the stored set wins even if older. The README tells producers to give each
  update a newer statement time.
- **A mutation with an older time**: a late input overwrites a mutation's set under the same source with an older time.
- **A fact returns**: deleted with its entity and the entity re-created, or cleared by a reconcile, before an older
  input carrying it returns late.
- **A storage reference lost**: N carried one, N+1 none; in order N's stays, late the entity keeps its earlier one.
- **Birth-time stamps follow the first input applied**: the indexing profile (permanent, `ingest.go:341-366`) and the
  hierarchy statements' time; message type follows the newest applied input with no stale set.
- **An unprofiled entity**: a late input none of whose sets applies still stamps the profile, as any message does.

## Migration Plan

No stored format changes. #853 stops before its code; its probe of a last delivery is carried in
`notes/park-probe.md` as evidence for `docs/contract.md`'s parked-message text. #854 (#842) edits `docs/contract.md`
after this. If #761 (nats.go 1.56.0) merges first, the probe is run again.

## Proving tests

1. **Restart test, seen to fail on today's code** (beside `settlement_integration_test.go:220`): the first helper
   receives N (P), pauses before applying, is killed; N+1 (Q) is published; the second helper applies N+1, then N. E
   holds P and Q, its message type is N+1's, `late_inputs_total` rose by one, nothing was dropped.
2. **In-process twin, the #830 proof**: N fails once with a retryable error while N+1 applies; then N applies late.
3. **Generated check through the lane and the real record**: generated inputs with distinct times per set are
   delivered in a generated order, with repeated deliveries; the (predicate, source) sets equal in-order
   application's; birth-time stamps and message type are outside the oracle. Seed and checks recorded.
4. **Unit tests**, hierarchy inference on and off: the newest input's redelivery is dropped, counted, reads nothing;
   a late input on a deleted entity is dropped and writes no container; an equal-time set keeps the stored one; the
   message type is kept.

## Open Questions

1. Narrowing #98 for late inputs. **Answered by the owner** (2026-12-02, PR #857 comment 7350049275): "Accept
   narrowing for late inputs (recommended)".
2. #853's wait. **Answered by the owner** (same comment): "(a) after a Fable read of #857 (recommended)"; the Fable
   read (comment 7350136998) backed applying late, so (a) holds: #853 stops before its code and this change closes #830.
3. Accept the declared limits in Risks? Recommended: yes; the Fable read accepts them with the two it added (a set
   cleared by a reconcile returns; a storage reference lost). For the proposal judge.
