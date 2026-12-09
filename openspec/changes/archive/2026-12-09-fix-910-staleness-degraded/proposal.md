# Proposal: fix-910-staleness-degraded

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:aedf03fc2fef

Track: `quick`. It changes the text of one existing Requirement in one capability (`graph-readiness`, "Every producer
exports its staleness") and adds no Requirement. Closes #910. Milestone `v0.1.0-alpha.16`, second in its order.

## Why

A follower index that has caught up but is degraded exports `staleness_seconds` as NaN, which the spec defines as "an
age that is not known". The age is known: it is 0. `ComputeIndexStatus` leaves `StalenessMs` at 0 once the floor
reaches the target (`graph/readiness/index_status.go:74`, `stalenessMs` at `:204-207`); the follower then forces
`Ready` false when an entity is damaged, a write is unresolved or the feed is lost (`graph/follower/follower.go:587-590`);
and `stalenessSeconds` reads not ready with `StalenessMs` 0 as NaN (`graph/readiness/gauges.go:190-199`). Every
producer on the follower meets it: graph-index, graph-embedding, graph-lexical, graph-clustering,
graph-index-spatial, graph-index-temporal, and a rule pack with an entity input. An operator alerting on
`staleness_seconds`, as the gauge's help advises, sees "unknown" exactly while an embedding provider is down or one
stored entity is damaged, though the index is current.

## What changes

- `stalenessSeconds` reads 0 when the envelope is ready **or** its indexed revision has reached a target revision above
  0, the same coverage test `ComputeIndexStatus` uses for `Ready`. Otherwise unchanged: `StalenessMs / 1000` when above
  0, NaN when not known.
- `TestGaugesProjectStaleness` gains the case: a `degraded`, not-ready envelope with indexed revision = target
  revision = 7 and `StalenessMs` 0 reads 0; one with indexed 6, target 7 still reads NaN. The first fails today.
- The spec delta adds that coverage clause to the Requirement and a scenario for it.

What an operator sees change: `semengine_<subsystem>_staleness_seconds` on a follower reads 0, not NaN, while the index
is caught up but degraded. No envelope field, subject, stored value or configuration changes. A backlog producer
publishes no revisions, so it is unaffected.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix in the gauge projection, not the follower.** Recommended: `stalenessSeconds` is the one place the envelope
  becomes the gauge, and the envelope already says the index is covered (`indexed_revision >= target_revision`), so
  the gauge reads it there. Other option: have the follower put a nonzero `StalenessMs` on its override, which would
  make the envelope claim an age of at least 1 ms for an index that is current.
- **The envelope's `staleness_ms` stays as it is.** Recommended: its spec already reads 0 as "ready or unknown", and a
  reader can tell a covered index by its revisions, as the gauge now does. Other option: add an envelope field.
- **An empty graph whose feed is lost still reads NaN.** Recommended: with target 0 there is no revision to show
  coverage, and a lost feed is the case where the age truly stops being known. Other option: none smaller.

## Impact

`graph/readiness/gauges.go` (one case in `stalenessSeconds` and its doc comment), `gauges_test.go` (two assertions),
and the `graph-readiness` spec delta. No exported symbol, `go.mod` or doc change. No other open pull request touches
these files (#920 changes only its own `openspec/changes/fix-909-container-updated-at/`).
