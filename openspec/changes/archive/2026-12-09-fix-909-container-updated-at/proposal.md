# Proposal: fix-909-container-updated-at

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:1d97bbcf8f3c

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the contract is
`graph.EntityState.UpdatedAt`'s doc comment, "when this entity state was last modified" (`graph/types.go:41`), which
the in-process create breaks. Closes #909. Milestone `v0.1.0-alpha.16`, first in its order.

## Why

A hierarchy container is stored with `updated_at` zero. `ensureContainerExists` builds the container with no
`UpdatedAt` (`graph/inference/hierarchy.go:247-253`) and calls graph-ingest's `CreateEntity`, which hands it to
`createEntityWithReceipt` (`processor/graph-ingest/ingest.go:412-418`); that path stores the entity as given
(`ingest.go:605` on). Every other write stamps the field: the mutation create when it is zero
(`canonical_mutations.go:197`), replace, append, the stream lane's merge and its birth. The temporal index gives an
entity with no observation and a zero `UpdatedAt` an unusable time (`processor/graph-index-temporal/index.go:59-85`),
so with hierarchy on every container is left out of every range answer and counted in every reply's
`unusable_times`, whose gauge never reads 0.

## What changes

- `createEntityWithReceipt` sets `UpdatedAt` to `time.Now()` when it is zero, as the mutation create does, before it
  serializes the entity. A time the caller set is kept.
- A unit test over the mock bucket births a member with hierarchy on and reads back the member and its three
  containers: each stored `UpdatedAt` lies between `time.Now()` taken before and after the create. A second case gives
  the entity a set time and checks it is stored unchanged. The first fails on today's code.

What an operator sees change: a hierarchy container's `updated_at` is its write time instead of
`0001-01-01T00:00:00Z`, so the temporal index places it and `unusable_times` no longer counts it. No subject, reply
shape, stored field or configuration changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Stamp in graph-ingest's in-process create, only when zero.** Recommended: the issue's smallest fix; it covers
  every in-process caller, not only the hierarchy inference, and matches the mutation create. Other option: set
  `UpdatedAt` in `ensureContainerExists`, which leaves other in-process callers storing zero.
- **Containers already stored with zero stay zero.** Recommended: a container is never written again after its birth,
  so they stay unusable until the deployment is wiped, which is how deployments upgrade. Other option: a one-off
  repair pass.
- **No spec delta.** Recommended: the field's doc comment already promises the behaviour, and `graph-entity-writes`
  states nothing on `updated_at` for any lane. Other option: add a scenario saying every lane's write stamps it.

## Impact

`processor/graph-ingest/ingest.go` (one guarded assignment) and `hierarchy_birth_test.go` (one test). No exported
symbol, `go.mod` or doc change. No other open pull request touches these files.
