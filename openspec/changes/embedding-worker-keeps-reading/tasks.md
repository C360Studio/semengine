# Tasks: embedding-worker-keeps-reading

One pull request, #1218 (`Closes #1098`). Premises are at base `f82f950e`. No task changes a gate file. #750 (PR #1217)
merges first; this branch then merges `main`.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. The change

- [ ] 2.1 The Worker keeps reading its watch and embeds what the bucket holds when a lane is free (D1, D2), in
  `graph/embedding/worker.go`: `follow` (`:347-372`) waits on `SubmitBlocking` (`:365`) today, and `handleKVEntry`
  (`:401-405`) acts on the delivered value. Tests: the six the `embedding-index` delta adds, each seen to fail first on
  the unchanged code or, where the behaviour is new, by a mutant. `TestWorkerRunLeavesNoWatchDelivery`
  (`worker_integration_test.go:54`) backs the delivery up through a busy lane, which can no longer happen; it moves to
  `backloggedBucket` (`vector_cache_integration_test.go`), as the vector cache's test does. Check: the package's unit
  and integration tests under `-race`, those of `processor/graph-embedding`, and `task mutate:check` on each row of
  D2's table, recorded in `notes/2.1.md`.
- [ ] 2.2 The slow-consumer line names the stream and the consumer (D3), in `handleError`
  (`natsclient/client.go:1912-1936`). Tests: the two the `transport-client` delta adds, the first seen to fail first,
  and the existing one with the three attributes shown absent. Check: `natsclient`'s unit and integration tests,
  recorded in `notes/2.2.md`.
- [ ] 2.3 The measurement of `design.md`, "Measured", repeated on the finished code after #750 is merged in. Check: no
  message dropped on the Worker's watch, in a pull request comment.
- [ ] 2.4 The sentences this makes false or that are missing: the doc comments of `Run`, `follow`, `TerminalCallback`
  and `workerQueueCapacity`; `graph/embedding/README.md`, "Running the Worker and the cache"; `natsclient/README.md`,
  what the slow-consumer line says and how to read it; the `graph/embedding` and `natsclient` rows of the admission
  ledger. Check: `task docs:check`, `task ledger:diff`.
- [ ] 2.5 The pull request body carries the release note on the log line. Check: the body.

## 3. Close

- [ ] 3.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 3.2 Archive the change and sync the specs, after the approving review record. Check: `task spec:check`.
