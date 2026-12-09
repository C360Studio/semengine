# Tasks: fix-909-container-updated-at

One PR. Gates per code task: `task verify` on a clean tree. The test is seen to fail before the fix.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:1d97bbcf8f3c`:
  <https://github.com/C360Studio/semengine/pull/920#issuecomment-7559191711>

## 1. The fix

- [x] 1.1 Test first: `TestInProcessCreateStampsUpdatedAt` in `processor/graph-ingest/hierarchy_birth_test.go`
  births a member through `CreateEntity` with hierarchy on, over the mock bucket, and reads back the member and its
  three containers: each stored `UpdatedAt` lies between `time.Now()` taken before and after the call. A second case
  sets the member's `UpdatedAt` to 2020-01-01 and checks it is stored unchanged. Premises:
  `hierarchy_birth_test.go:44-63`, `graph/inference/hierarchy.go:247-253`. Check: seen to fail on the base, quoted in
  `notes/1.1-1.2.md`.
- [x] 1.2 `createEntityWithReceipt` sets `UpdatedAt` to `time.Now()` when it is zero, before serializing. Premises:
  `processor/graph-ingest/ingest.go:605-670`, `canonical_mutations.go:197-199`. Check: the test passes; `task verify`.
- Evidence for 1.1 and 1.2: the test failed first (quoted in `notes/1.1-1.2.md`); `task verify` passed on a clean
  tree at `b6c70811` (`verify: ok`).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `a799ba19` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/920#issuecomment-7560226957>
- [x] 2.2 Archive: `openspec archive fix-909-container-updated-at` in one documents-only commit. Check:
  `task spec:check`.
