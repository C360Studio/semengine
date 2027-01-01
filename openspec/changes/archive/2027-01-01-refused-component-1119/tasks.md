# Tasks: refused-component-1119

One pull request, #1246 (`Closes #1119`). Line numbers are at `4b5876cd`. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The check

- [x] 2.1 The branch has `main` merged at `4b5876cd`. #646 (PR #1245) follows this change and merges `main` with it in.
  Check: `git merge-base --is-ancestor 4b5876cd HEAD` exits 0.
- [x] 2.2 Write the failing tests in `config/manager_integration_test.go`, one for each scenario of the requirement. The
  put the server refuses uses a NATS user that may not publish to that key, on the test's own server. Check: each fails
  on the unchanged code for the reason its scenario gives, except "A put the server refuses", which states what stays.
- [x] 2.3 `PutComponentToKV` (`config/manager.go:1096`) takes `revMu`, checks a draft, puts, and applies under the same
  lock; `applyRevision` (`:1060`) shares its body with it. Check: 2.2 passes under `-race`, and the package's other
  tests pass unedited, `TestPutKeepsANewerRevisionTheWatcherApplied` among them.
- [x] 2.4 `task mutate:check` on `config/manager.go`, each caught: the check removed; `Validate` left out of it; the lock
  released before the put; memory applied before the put.
- [x] 2.5 Record in `notes/2.md` why examples are enough: one check with one order, and the concurrent case repeats.

## 3. Documents

- [x] 3.1 The doc comments of `PutComponentToKV` (`:1085`) and `revMu` (`:83`), `config/doc.go` and the "Next-boot
  writes" section of `config/README.md` (`:372`): a refused component is not stored, what the check covers, how to trade
  a subject between two components, and that two programs on one bucket are not covered. Check: `task docs:check`.
- [x] 3.2 The `config` row of `docs/admission-ledger.yaml`: the changed behaviour. Check: `task ledger:check`.
- [x] 3.3 The pull request body carries the release note: a refused component is no longer stored, and the three cases
  where a caller has to add it again.

## 4. Close

- [x] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [x] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.

## 5. Review round 1

- [x] 5.1 `Config.Clone` (`config/config.go:143`) copies the component map in both fallbacks, so a draft never shares
  it. Check: `TestRefusedReplacementKeepsTheComponentInMemory` and `TestFailedPutLeavesMemoryUnchanged`, each seen to
  fail first on a configuration that does not encode and one that does not decode.
- [x] 5.2 The tests compare memory with component names and types they spell out, and count writes by the bucket's last
  sequence.
- [x] 5.3 `task mutate:check` with the copy removed from each fallback, each caught.
