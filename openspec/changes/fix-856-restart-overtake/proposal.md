# Proposal: fix-856-restart-overtake

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:cbfab8131a00

Track: `design`. A Requirement is added and two capabilities change (`graph-ingest-recovery`,
`graph-entity-writes`). Closes #856 and #830.

## Why

graph-ingest keeps, per entity and stream, the sequence of the newest input it applied, and drops as a redelivery any
input at or below it. An older input that arrives after a newer one is therefore dropped unapplied, and every
(predicate, source) set it carried that the newer one did not is lost with no error. It happens after a restart
(#856): the probe (`notes/probe.md`, nats.go v1.55.0 with nats-server v2.15.3 and the pinned image) shows an input the
stopped process held unsettled comes back only after `AckWait`, while a newer one it never received comes at once. It
happens within one process too (#830): an input that failed and was sent back returns after a newer one applied.
`docs/contract.md` tells a consumer its part after a restart on a disk stream is "nothing".

## What changes

- An input whose sequence **equals** the record's is the newest applied input coming back (the record is written only
  after the entity write commits): it is dropped and counted as today, reading nothing.
- An input **below** the record's is **applied late**: dropped as today only when its entity is absent, checked
  before any hierarchy inference; otherwise each (predicate, source) set applies only when strictly newer, by
  statement time, than the stored set of its key; it never takes the entity's message type or storage reference; it
  moves neither the record nor the readiness time.
- The record and its stored format are unchanged. ENTITY_STATES' format and `graph.ReplaceBySource` are unchanged.
- One counter is added, `semengine_graph_ingest_late_inputs_total`.
- `docs/contract.md`'s disk-stream row keeps "nothing" and names the declared limits. The graph-ingest README tells
  producers that after a restart statement time decides, not arrival: give each update a newer time.
- #853's in-memory wait is not built; #853 stops before its code. Its probe of a last delivery is carried as
  evidence (`notes/park-probe.md`).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An older input fills in what newer inputs left, instead of being dropped** (recommended), over stamping every
  (predicate, source) set with the stream position that wrote it, which is exact for equal times but adds stored
  state that every write and read carries.
- **The newest applied input coming back is still dropped** (recommended): it is known to be applied, so it keeps
  today's exact behaviour and only older inputs take the late path.
- **This narrows your ruling that equal statement times apply in arrival order (#98)**, for late inputs only.
  Answered by you: accepted.
- **Declared limits instead of more machinery** (`design.md` "Risks"): ties among older inputs, a later mutation with
  an older time, a fact deleted or cleared by a reconcile that returns, a lost storage reference, birth-time stamps
  that follow the first input applied.
- **A new count for inputs applied late** (recommended), with the dropped-redelivery count kept for inputs still
  dropped.
- **This change also fixes #830, and #853's wait is never built.** Answered by you: yes, after the Fable read, which
  backed it.

## Impact

`processor/graph-ingest/keyed_ingest.go`, `entity_writes.go`, `metrics.go`, `README.md` and their tests;
`docs/contract.md`; the `graph-ingest-recovery` and `graph-entity-writes` specs. No exported Go surface changes. #853
stops before its code. #859 (an input parked after three immediate retries in an outage) stays separate.
