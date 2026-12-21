# Tasks: graph-ingest-leftovers-300

Track: `design` (`design.md`). One PR. Gate per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The exported create (D1)

- [ ] 1.1 `Component.CreateEntity` and `createEntityWithReceipt` (`processor/graph-ingest/ingest.go:408-418`,
  `:605-692`) become `createEntity(ctx, entity) error`; `hierarchyStore.CreateEntity` (`component.go:48`) refuses a
  nil context and calls it; test callers follow, and `hierarchy_sync_integration_test.go:107`, `:192` read the
  birth's revision from the bucket. Check: `git grep -n -F 'Component) CreateEntity' processor/` prints nothing;
  `go test -race ./processor/graph-ingest/`; the hierarchy store's nil-context test passes.

## 2. Small leftovers (D2)

- [ ] 2.1 Point `TestIngestEntity_InvalidPredicate_NothingPersisted` (`structural_predicate_gate_test.go:284`) at the
  lane's entry (`applyIngest`); then `ingestEntity` (`ingest.go:75-104`) drops its `prepareFactProjection` call and
  the `validateTriplePredicates` call behind it. Check: a mutation check removing `applyIngest`'s
  `prepareFactProjection` refusal (`keyed_ingest.go:281`) is detected by the test.
- [ ] 2.2 `waitForStream` (`consume.go:184-219`) calls `retry.Do` with 30 attempts, 100 ms initial delay, ×1.5,
  2 s cap, no jitter. Check: `go test -race ./processor/graph-ingest/`; the integration tests that start before
  their stream exists pass (`task test:integration:changed`).
- [ ] 2.3 `handleCanonicalDelete` (`canonical_mutations.go:448`) calls `deleteEntity` and counts an error other than
  a revision mismatch; `deleteEntityAtRevision` (`ingest.go:694-720`) goes, its tests move to the handler or go
  where the handler test already covers them. Check: `go test -race ./processor/graph-ingest/`.
- [ ] 2.4 `clearEntityPoisonOnDelete`, `OnCommit`, `OnValidRead` (`poison_inventory.go:158-191`) become one
  `clearEntityPoison(id, proofRev)`; `entity_writes.go:464` returns `natsclient.ErrKVKeyNotFound` without its
  inner `retry.NonRetryable`; `streamLaneMsg` (`statement_metadata_test.go:31`) gives way to
  `keyedIngestTestMsg`. Check: `go test -race ./processor/graph-ingest/`.

## 3. Records (D1, D3)

- [ ] 3.1 The graph-ingest admission-ledger row's `known_risks` "Removed:" list names `CreateEntity`. Check:
  `task ledger:check`.
- [ ] 3.2 File the `backlog` issue for the entity cache (#300 section C, the 2026-10-18 ruling, the `cacheGen`
  growth note); the PR body links it and lists the left items with their reasons and `Component.CreateEntity` for
  the upgrade page. Check: the issue URL in the PR body.

## 4. Verify and land

- [ ] 4.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
- [ ] 4.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
- [ ] 4.3 Archive the change (`openspec archive graph-ingest-leftovers-300`) in one documents-only commit.
