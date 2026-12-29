# Tasks: embedding-follower-keys-only

One pull request, #1217 (`Closes #750`). Premises are at base `3fbc6eb3`. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high):
  <https://github.com/C360Studio/semengine/pull/1217#issuecomment-8192461356>

## 2. The change

- [x] 2.1 graph-embedding sets `KeysOnly` (`processor/graph-embedding/component.go:320`) and counts its input in
  `reconcileLocked` (`hop1.go:73`) instead of `deliver` (`hop1.go:34`). Tests, the first two seen to fail first:
  `TestWatchCarriesKeysOnly` (the server lists one consumer on `KV_ENTITY_STATES`, headers only),
  `TestDataFlowCountsEachEntityRead` (deletes count none, merged writes once) and `TestDataFlowCountsReplayedBytes`.
  `TestRecreatedRevisionWaitsForWorker` waits on the input count of a delivery (`hop1_integration_test.go:588-612`) and
  must wait on the delivered revision instead. Check: the package's integration tests, and `task mutate:check` on the
  field and on the count, recorded in `notes/2.1.md`.
- [x] 2.2 The sentences this makes false: `DataFlow`'s doc comment and `deliver`'s in `processor/graph-embedding`, its
  `README.md:145`, and its admission-ledger row. Check: `task docs:check`, `task ledger:diff`.
- [x] 2.3 `docs/boot.md:77-89`: every reader by name, the rule of D4, the figures of `inventory.md` § 4, and 134 MB
  for the test's store. Check: `task docs:check`; the list matches `inventory.md` § 1.
- [x] 2.4 The pull request body carries the release note on the input count. Check: the body.

## 3. Close

- [x] 3.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
  Passed at `6a3346a8`, `main` merged in.
- [x] 3.2 Archive the change and sync the spec, after the approving review record. Check: `task spec:check`.
  Approved at `25624b71`: <https://github.com/C360Studio/semengine/pull/1217#issuecomment-8193679546>. The archive commit
  also takes that record's two wording points, in `docs/boot.md` and the spec's first scenario.
