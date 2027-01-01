# Tasks: config-push-deletes-646

One pull request, #1245 (`Closes #646`). Line numbers are at `4b5876cd`; #1119 moves them. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The push

- [x] 2.1 Merge `main` with #1119 (PR #1246) in it, since both change `config/manager.go`, its documents and its ledger
  row. Check: `git merge-base --is-ancestor <merge commit of #1246> HEAD` exits 0.
- [x] 2.2 Write the failing tests in `config/manager_arbitration_integration_test.go`, one for each scenario of the two
  added requirements and of "Deletes come between". The delete that fails is refused by a NATS user that may not publish
  to that one key, on the test's own server; #1119 adds the helper `deniedPublishClient` for that. Check: each fails on
  the unchanged code for the reason its scenario gives, except the two that state what stays ("Keys a boot does not read
  stay", "An equal or older file").
- [x] 2.3 `establishPlatformIdentity` (`config/manager.go:1327`) returns the configuration keys it listed; `arbitrate`
  (`:461`) passes them to `pushToKV` (`:1254`), which deletes the stale ones before `version`. Check: 2.2 passes under
  `-race`, and the package's other tests pass, edited only where 2.5 says.
- [x] 2.4 `task mutate:check` on `config/manager.go`, each caught: the deletes after `version`; `model_registry` left
  out; the one-token limit dropped; the warning removed; a failed delete ignored.
- [x] 2.5 Change `syncFromKV`'s repair text (`:1682`), and in `TestStoredUndeclaredKeyFailsStart` turn the case "a newer
  file without" from a second failure into two starts that succeed. Check: that test passes.
- [x] 2.6 Record in `notes/2.md` why examples are enough here: the input is a set difference over three kinds of key,
  and the order has one rule, which its own test reads from the stream.

## 3. Documents

- [x] 3.1 `config/README.md` ("Which copy wins", "When Start fails", "Next-boot writes") and `config/doc.go:127-145`:
  what a newer file removes, the warning, how to keep a runtime addition, how to read a removed value from the key's
  history, and that a delete is not a purge. `docs/boot.md:118-126` and its table: the same in one line. The doc
  comments of `DeleteComponentFromKV` (`:1012`) and `PutComponentToKV` (`:1085`). Check: `task docs:check`, and
  `git grep -n "stays in the bucket as it is\|does not delete keys"` finds nothing outside `openspec/`.
- [x] 3.2 The `config` row of `docs/admission-ledger.yaml`: the changed behaviour. Check: `task ledger:check`.
- [x] 3.3 The pull request body carries the release note covering the check before the first upgraded start, what
  the first newer-file push clears, what SemSource can remove and which of its tests will fail.

## 4. Close

- [x] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [x] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.

## 5. Review round 1

- [x] 5.1 `CompareVersions` refuses a part with a sign or a leading zero, so a malformed version selects the bucket, as
  the requirement "Versions compare as semantic versions" says. Check: `TestMalformedVersionRemovesNothing` and
  `TestCompareVersions`, each seen to fail first, and a mutant for each half of the check, each caught.
- [x] 5.2 Check which versions the consumers ship, in the repositories `docs/inventory-scope.md` lists. `notes/5.md`
  has the result.
- [x] 5.3 The documents say that a retry repeats a push cut short before the version write, that a stored component can
  be disabled, and that validation refuses an empty registry.
