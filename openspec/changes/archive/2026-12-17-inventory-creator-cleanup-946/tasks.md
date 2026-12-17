# Tasks: inventory-creator-cleanup-946

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:f8c81da99d72`:
  <https://github.com/C360Studio/semengine/pull/1054#issuecomment-7806769457>

## 1. The change

- [x] 1.1 In `natsclient/storagereport/storage_inventory_integration_test.go`, add `defer closeClient(t, creator)` right
  after `creator` connects, and replace `require.NoError(t, creator.Close(ctx))` with `closeClient(t, creator)`.
  Check: with an assertion planted to fail after `creator.JetStream()`, and again with one planted just before the
  close, only the planted assertion fails: no connection is reported open and the package's next tests pass. The same
  first plant on `main` leaves one connection open and fails the next reset. Without a plant the package passes;
  `task verify` passes.
  Evidence at `cb34a5ba`: <https://github.com/C360Studio/semengine/pull/1054#issuecomment-7807105243>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Done: codex APPROVE at `6e964cfb`,
  <https://github.com/C360Studio/semengine/pull/1054#issuecomment-7807455882>.
- [x] 2.2 Archive: `openspec archive inventory-creator-cleanup-946` in one documents-only commit. Check:
  `task spec:check`.
