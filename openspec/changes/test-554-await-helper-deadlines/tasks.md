# Tasks: test-554-await-helper-deadlines

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 graph-index's `await` polls under `t.Context()` with no deadline of its own; `waitBound`'s doc comment names
  the cleanup it still bounds; `ownDeadlineRecord["processor/graph-index"]` 6 to 5. Premises:
  `processor/graph-index/index_integration_test.go:49-50`, `:204-214`; `internal/harness/probe/await.go:21-47`.
  Check: a condition never met is shown to hang until `go test -timeout`; the package's integration tests pass;
  `TestNoOwnDeadlineInTests`; `task verify`.
- [ ] 1.2 The follower's two polls (`graph/follower/follower_integration_test.go:313`, `:800`) wait under
  `t.Context()`; `waitBound`'s doc comment names what still takes it; `ownDeadlineRecord["graph/follower"]` 3 to 1.
  Check: each poll is shown to hang until `go test -timeout` when its condition is never met;
  `TestFollowerRunReturnsAndLeavesNothing` and the lost-feed tests pass; `task verify`.
- [ ] 1.3 The six budgets in `processor/graph-ingest/merge_entity_integration_test.go` become `time.Hour`, with the
  reason in the file's header; `ownDeadlineRecord["processor/graph-ingest"]` 150 to 144. Premises: nats.go v1.56.0
  `jetstream/jetstream.go:461`, `:1277-1282`, `stream.go:566`, `publish.go:248`. Check: the probe of nats.go's 5 s
  default is on the PR; a merge that replaces instead of merging still fails
  `TestIntegration_MergeEntity_SecondWriteMergesTriples`; the six tests pass; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-554-await-helper-deadlines` in one documents-only commit. Check:
  `task spec:check`.
