# Tasks: graph-ingest-leftovers-300

Track: `design` (`design.md`). One PR. Gate per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:87ee50c75609`:
  <https://github.com/C360Studio/semengine/pull/1075#issuecomment-7917645609>

## 1. The exported create (D1)

- [x] 1.1 Remove `Component.CreateEntity` (`processor/graph-ingest/ingest.go:408-418`); `createEntityWithReceipt`
  (`:605-692`) becomes `birthEntity(ctx, entity) (uint64, error)`, returning the atomic create's revision without a
  clone; the encoded `createEntity` (`entity_writes.go:125`) is unchanged. `hierarchyStore.CreateEntity`
  (`component.go:48`) refuses a nil context and returns the error, discarding the revision. Test callers follow;
  `hierarchy_sync_integration_test.go:107`, `:192` compare the returned birth revision with the following `Get`.
  Check: `git grep -n -F 'Component) CreateEntity' processor/` prints nothing; `go test -race
  ./processor/graph-ingest/`; a mutation check adding a second write inside the birth is detected by both
  hierarchy tests; the hierarchy store's nil-context test passes.

## 2. Small leftovers (D2)

- [x] 2.1 `TestIngestEntity_InvalidPredicate_NothingPersisted` (`structural_predicate_gate_test.go:284`) drives
  `applyIngest` with a matching applied sequence seeded in a real lane guard and expects Terminate and the
  predicate error before any write. Then `applyIngest` prepares once before the guard and calls
  `mergeEntityOnLane` directly for a fresh input, keeping its failure log; `ingestEntity` (`ingest.go:75-104`) goes;
  its tests drive the preparation boundary or `applyIngest`. Check: a mutation check removing `applyIngest`'s
  `prepareFactProjection` refusal (`keyed_ingest.go:281`) is detected by the test.
- [x] 2.2 `waitForStream` (`consume.go:184-219`) calls `retry.DoWithResult` for the stream's creation time with 30
  attempts, 100 ms initial delay, ×1.5, 2 s cap, no jitter, returning after the final failure. Check:
  `go test -race ./processor/graph-ingest/`; the integration tests that start before their stream exists pass (`task test:integration:changed`).
- [x] 2.3 `handleCanonicalDelete` (`canonical_mutations.go:448`) calls `deleteEntity` and counts an error other than
  a revision mismatch; `deleteEntityAtRevision` (`ingest.go:694-720`) goes, its tests move to the handler or go
  where the handler test already covers them. Check: `go test -race ./processor/graph-ingest/`.
- [x] 2.4 `clearEntityPoisonOnDelete`, `OnCommit`, `OnValidRead` (`poison_inventory.go:158-191`) become one
  `clearEntityPoison(id, proofRev)`; `entity_writes.go:464` returns `natsclient.ErrKVKeyNotFound` without its
  inner `retry.NonRetryable`; both test message fixtures stay. Check: `go test -race ./processor/graph-ingest/`.

## 3. Records (D1, D3)

- [x] 3.1 The graph-ingest admission-ledger row's `known_risks` "Removed:" list names `CreateEntity`. Check:
  `task ledger:check`.
- [x] 3.2 File the `backlog` issue for the entity cache (#300 section C, the 2026-10-18 ruling, the `cacheGen`
  growth note); the PR body links it and lists the left items with their reasons and `Component.CreateEntity` for
  the upgrade page. Check: the issue URL in the PR body.

## 4. Verify and land

- [x] 4.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
  `verify: ok` at 74510294 (<https://github.com/C360Studio/semengine/pull/1075#issuecomment-7929879496>).
- [x] 4.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
  codex (gpt-6.3-astra, high) approved 74510294: <https://github.com/C360Studio/semengine/pull/1075#issuecomment-7930486967>
- [x] 4.3 Archive the change (`openspec archive graph-ingest-leftovers-300`) in one documents-only commit.
