# Tasks: config-runtime-version-647

One pull request, #1247 (`Closes #647`). Line numbers are at `4b5876cd`; #1119 and #646 move them. No task changes a
gate file.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 2. The call

- [ ] 2.1 Merge `main` with #1119 (PR #1246) and #646 (PR #1245) in it. Check: `git merge-base --is-ancestor <merge
  commit> HEAD` exits 0 for both.
- [ ] 2.2 Write the failing tests in `config/manager_arbitration_integration_test.go`, one for each scenario of the
  added requirements. Check: each fails first for the reason its scenario gives, except "A component write alone", which
  states what stays.
- [ ] 2.3 Add `AdvanceVersion` beside `DeleteComponentFromKV` (`config/manager.go:1025`), over `store()` (`:238`),
  `parseSemVer` (`config/config.go:966`) and `UpdateWithRetry` (`natsclient/kv.go:308`), and change the hint (`:500`).
  The refusal names which fault it found (missing, not a string, not `major.minor.patch`) and the bucket. Check: 2.2
  passes under `-race` and the package's other tests pass unedited.
- [ ] 2.4 `task mutate:check` on `config/manager.go`, each caught: a plain put in place of the guarded write; the minor
  number raised instead of the patch; a missing version read as `0.0.0`; the hint restored.
- [ ] 2.5 Record in `notes/2.md` why examples are enough: one counter with one rule, and the concurrent case repeats.

## 3. Documents

- [ ] 3.1 `config/README.md` ("Which copy wins", "Next-boot writes"), `config/doc.go` and `docs/boot.md:118-126`: when
  to call it, store first and advance second, raise the minor number in the file, and that a raised file still wins. The
  doc comment of `AdvanceVersion` says that a retry cannot end a refusal, what does for each fault (design, D3), and what
  the next start can remove. The doc comments of `PutComponentToKV` (`:1085`) and `DeleteComponentFromKV` (`:1012`) name
  the call. Check: `task docs:check`.
- [ ] 3.2 The `config` row of `docs/admission-ledger.yaml`: the contract line for `AdvanceVersion`, with SemSource as its
  caller. Check: `task ledger:check`.
- [ ] 3.3 The pull request body carries the release note: the new call, who needs it, and the minor-number rule.

## 4. Close

- [ ] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.
