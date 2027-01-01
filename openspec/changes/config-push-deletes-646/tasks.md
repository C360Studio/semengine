# Tasks: config-push-deletes-646

One pull request, #1245 (`Closes #646`). Line numbers are at `4b5876cd`; #1119 moves them. No task changes a gate file.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 2. The push

- [ ] 2.1 Merge `main` with #1119 (PR #1246) in it, since both change `config/manager.go`, its documents and its ledger
  row. Check: `git merge-base --is-ancestor <merge commit of #1246> HEAD` exits 0.
- [ ] 2.2 Write the failing tests in `config/manager_arbitration_integration_test.go`, one for each scenario of the two
  added requirements and of "Deletes come between". The delete that fails is refused by a NATS user that may not publish
  to that one key, on the test's own server; #1119 adds the helper `deniedPublishClient` for that. Check: each fails on
  the unchanged code for the reason its scenario gives, except the two that state what stays ("Keys a boot does not read
  stay", "An equal or older file").
- [ ] 2.3 `establishPlatformIdentity` (`config/manager.go:1327`) returns the configuration keys it listed; `arbitrate`
  (`:461`) passes them to `pushToKV` (`:1254`), which deletes the stale ones before `version`. Check: 2.2 passes under
  `-race`, and the package's other tests pass, edited only where 2.5 says.
- [ ] 2.4 `task mutate:check` on `config/manager.go`, each caught: the deletes after `version`; `model_registry` left
  out; the one-token limit dropped; the warning removed; a failed delete ignored.
- [ ] 2.5 Change `syncFromKV`'s repair text (`:1682`), and in `TestStoredUndeclaredKeyFailsStart` turn the case "a newer
  file without" from a second failure into two starts that succeed. Check: that test passes.
- [ ] 2.6 Record in `notes/2.md` why examples are enough here: the input is a set difference over three kinds of key,
  and the order has one rule, which its own test reads from the stream.

## 3. Documents

- [ ] 3.1 `config/README.md` ("Which copy wins", "When Start fails", "Next-boot writes") and `config/doc.go:127-145`:
  what a newer file removes, the warning, how to keep a runtime addition, how to read a removed value from the key's
  history, and that a delete is not a purge. `docs/boot.md:118-126` and its table: the same in one line. The doc
  comments of `DeleteComponentFromKV` (`:1012`) and `PutComponentToKV` (`:1085`). Check: `task docs:check`, and
  `git grep -n "stays in the bucket as it is\|does not delete keys"` finds nothing outside `openspec/`.
- [ ] 3.2 The `config` row of `docs/admission-ledger.yaml`: the changed behaviour. Check: `task ledger:check`.
- [ ] 3.3 The pull request body carries the release note covering the check before the first upgraded start, what
  the first newer-file push clears, what SemSource can remove and which of its tests will fail.

## 4. Close

- [ ] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.
