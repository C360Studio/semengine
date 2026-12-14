# Tasks: test-554-await-helper-deadlines

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:b0192457fcd4`
  (<https://github.com/C360Studio/semengine/pull/985#issuecomment-7683441376>), then, after review round 1, at
  `sha256:5840a0fbc3e2`: <https://github.com/C360Studio/semengine/pull/985#issuecomment-7684924360>

## 1. The fix

- [x] 1.1 graph-index's `await` polls under `t.Context()` with no deadline of its own; `waitBound`'s doc comment names
  the cleanup it still bounds; `ownDeadlineRecord["processor/graph-index"]` 6 to 5. Premises:
  `processor/graph-index/index_integration_test.go:49-50`, `:204-214`; `internal/harness/probe/await.go:21-47`.
  Check: a condition never met is shown to hang until `go test -timeout`; the package's integration tests pass;
  `TestNoOwnDeadlineInTests`; `task verify`.

- Evidence for 1.1: the change is commit `f441d98b`. With `Follower.Indexed` returning 0 (`go test -overlay`),
  `TestIndexReplacementThroughEveryIndex` hung at `await` (`index_integration_test.go:209`) until `panic: test timed
  out after 1m30s`. `task verify` on a clean tree at `f441d98b`: `verify: ok`, the package's integration tests
  included. Details: <https://github.com/C360Studio/semengine/pull/985#issuecomment-7683382397>

- [x] 1.2 The follower's two polls (`graph/follower/follower_integration_test.go:313`, `:800`) wait under
  `t.Context()`; `waitBound`'s doc comment names what still takes it; `ownDeadlineRecord["graph/follower"]` 3 to 1.
  Check: each poll is shown to hang until `go test -timeout` when its condition is never met;
  `TestFollowerRunReturnsAndLeavesNothing` and the lost-feed tests pass; `task verify`.

- Evidence for 1.2: commit `f441d98b`. With `loseFeed` never setting `feedLost`, `TestFollowerDeclaresLostFeed/deleted`
  hung at `follower_integration_test.go:799`; with the consumer-count condition never met,
  `TestFollowerRunReturnsAndLeavesNothing` hung at `:312`; both until `panic: test timed out after 1m30s`. Unmutated,
  both tests and `TestFollowerDeclaresLostFeedOnOutOfOrderDelivery` pass under `-race -tags integration`; `task
  verify`: `verify: ok`. Details: <https://github.com/C360Studio/semengine/pull/985#issuecomment-7683382397>
- [x] 1.3 The six budgets in `processor/graph-ingest/merge_entity_integration_test.go` become `time.Hour`, with the
  reason in the file's header; `ownDeadlineRecord["processor/graph-ingest"]` 150 to 144. Premises: nats.go v1.56.0
  `jetstream/jetstream.go:461`, `:1277-1282`; `natsclient/client.go:1573`, `:1581`; `natsclient/kv.go:40`, `:69-72`.
  Check: the probe of nats.go's 5 s default is on the PR; a merge that replaces instead of merging still fails
  `TestIntegration_MergeEntity_SecondWriteMergesTriples`; the six tests pass; `task verify`.

- Evidence for 1.3: commit `f441d98b`; the header's reason corrected by 1.4. The probe at nats.go v1.56.0: an
  unanswered `js.Stream` on a context with no deadline failed after 5 s; under a one-hour timeout it waited until
  cancelled at 8 s. The hour covers the calls `Start` makes straight to JetStream, not KV reads and writes (1.4).
  With `replaceEntity` merging over no stored statements, `TestIntegration_MergeEntity_SecondWriteMergesTriples`
  failed in 0.25 s (`expected: string("planning") actual: <nil>`). Unmutated, the six tests pass under `-race -tags
  integration`; `task verify`: `verify: ok`. Details: <https://github.com/C360Studio/semengine/pull/985#issuecomment-7683382397>

- [x] 1.4 Review round 1 (HIGH): the proposal, the merge-entity header, the task evidence and the PR description
  separate the removed test budget from natsclient's own 5 s per KV operation, which the hour does not reach and which
  stays. Premises: `natsclient/kv.go:40`, `:69-72`, `:81`, `:231`, `:254`, `:353`;
  `processor/graph-ingest/component.go:635`, `:664`. Check: a probe of `KVStore` under an hour; the six tests pass;
  `task verify`.

- Evidence for 1.4: a stalling `jetstream.KeyValue` given to `NewKVStore` saw a 5 s deadline under both a deadline-free
  and a one-hour parent; `KVStore.Get` and `Create` failed with `context deadline exceeded` after 5.002 s, parent
  error `<nil>`. The six tests pass under `-race -tags integration` (`ok processor/graph-ingest 2.152s`). Details and
  the paths checked: <https://github.com/C360Studio/semengine/pull/985#issuecomment-7684439377>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `ac940243` by codex (gpt-6.3-astra, high), after REQUEST CHANGES at `c166b33e` and APPROVE at `f460e9f3`:
  <https://github.com/C360Studio/semengine/pull/985#issuecomment-7687073002>
- [x] 2.2 Archive: `openspec archive test-554-await-helper-deadlines` in one documents-only commit. Check:
  `task spec:check`.
