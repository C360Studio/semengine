# Tasks: fix-904-stream-updated-at

One PR. Gates per code task: `task verify` on a clean tree. The test is seen to fail before the fix.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:22c9d695753c`:
  <https://github.com/C360Studio/semengine/pull/905#issuecomment-7520294007>

## 1. The fix

- [x] 1.1 Test first: `TestIntegration_StreamIngest_CreateStampsUpdatedAt` in
  `processor/graph-ingest/merge_entity_integration_test.go` decodes a stream message whose statement is stamped
  2020-01-01, runs `processIngest` on the absent key, waits on its return and acknowledgement, and reads
  `ENTITY_STATES`: the stored `UpdatedAt` lies between `time.Now()` taken before the decode and after the return.
  Premises: `merge_entity_integration_test.go:194-249`, `mutation_runtime.go:150-164`. Check: seen to fail on the
  base, quoted in `notes/1.1-1.2.md`.
- [x] 1.2 `extractEntityFromMessage` sets `UpdatedAt: time.Now()` on the state it builds. Premises:
  `processor/graph-ingest/ingest.go:207-211`, `entity_writes.go:185-212,269`. Check: the test passes; `task verify`.
- Evidence for 1.1 and 1.2: the test failed first (quoted in `notes/1.1-1.2.md`); `task verify` passed on a clean
  tree at `6ded8b12` (`verify: ok`), after review round 1 removed the test's own deadline.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `6ded8b12` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/905#issuecomment-7523470108>
- [x] 2.2 Archive: `openspec archive fix-904-stream-updated-at` in one documents-only commit. Check:
  `task spec:check`.
