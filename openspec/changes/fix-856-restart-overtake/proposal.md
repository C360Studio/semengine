# Proposal: fix-856-restart-overtake

Approved-by:

Track: `design`. A Requirement is added and two capabilities change (`graph-ingest-recovery`,
`graph-entity-writes`). Closes #856.

## Why

After a restart, graph-ingest can acknowledge input N of entity E as a redelivery without applying it. The probe
(`notes/probe.md`, nats.go v1.55.0 with nats-server v2.15.3 and the pinned image) shows how: an input the stopped
process held unsettled comes back only after `AckWait`, while N+1, which it never received, is delivered at once. N+1
applies and moves the entity's applied-sequence record past N, so N is then acknowledged unapplied and counted as a
dropped redelivery. Every (predicate, source) set N carried and N+1 did not is lost with no error, while
`docs/contract.md` tells a consumer its part after a restart on a disk stream is "nothing".

## What changes

- An input whose sequence the applied-sequence record covers is no longer dropped. It is **applied late**: it is
  dropped as today only when its entity is absent, checked before any hierarchy inference; otherwise each of its
  (predicate, source) sets applies only when strictly newer, by statement time, than the stored set of its key; it
  never takes the entity's message type or storage reference; it moves neither the record nor the readiness time.
- An exact redelivery therefore leaves the statements unchanged: every set is equal in time, and on an entity with
  an indexing profile nothing is written and the entity keeps its revision.
- The record and its stored format are unchanged; it now decides only whether an input is older than the newest one
  applied. ENTITY_STATES' format and `graph.ReplaceBySource` are unchanged.
- One counter is added, `semengine_graph_ingest_late_inputs_total`; `redeliveries_dropped_total` keeps counting the
  inputs still dropped (a late input whose entity is absent).
- `docs/contract.md`'s disk-stream row keeps "nothing" and names the declared limits; the graph-ingest README says
  the same.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An older input fills in what newer inputs left, instead of being dropped** (recommended), over stamping every
  (predicate, source) set with the stream position that wrote it, which is exact for equal times but adds stored
  state that every write and read carries.
- **This narrows your ruling that equal statement times apply in arrival order (#98)**, for late inputs only: a late
  input's equal-time set keeps the stored one, so an exact redelivery writes nothing. Keeping the ruling whole instead
  rewrites the entity on every exact redelivery, waking every follower. Whether a judge may rule this is yours.
- **Declared limits instead of more machinery** (`design.md` "Risks"): ties among older inputs, a later mutation with
  an older time, a fact deleted and its entity re-created before the older input returns, birth-time stamps that
  follow the first input applied.
- **A new count for inputs applied late** (recommended), with the dropped-redelivery count kept for inputs still
  dropped, over counting late inputs as dropped redeliveries, which they no longer are.
- **The wait #853 adds becomes removable**: once this change lands, a failed input that returns after a newer one is
  applied late, so the wait no longer prevents a loss. Whether it is removed in this change, later, or never built is
  Open Question 2 of `design.md`.

## Impact

`processor/graph-ingest/keyed_ingest.go`, `entity_writes.go`, `metrics.go`, `README.md` and their tests;
`docs/contract.md`; the `graph-ingest-recovery` and `graph-entity-writes` specs. No exported Go surface changes.
Order with #853, which touches the same files and Requirements, follows Open Question 2.
