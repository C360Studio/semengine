# Tasks: port-919-composition-cli

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail before the code it covers.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. Port

- [x] 2.1 Copy the pin's `composition/cli/main.go` and `main_test.go` (P1); change the import paths; drop `Dispatch`
  and rewrite the package comment to show `IsVerb` then `Main` (D1, F6); name the failed write in `ExitUsage`'s
  comment (F5). Add the ledger row `composition/cli` (`adapt`, contract from the spec delta). Check: `task build`;
  `git grep -n Dispatch composition/cli` is empty.
- [x] 2.2 D2: replace `frameworkRegistry` with test factories; the three ported tests pass against them, each seen to
  fail when its assertion's input is changed.
- [x] 2.3 F7: `TestCLIExitCodes` (every P2 row, with a writer that accepts a prefix then fails) and `TestIsVerb`;
  one `task mutate:check` of `validate`'s `len(result.Errors) > 0`, recorded as detected or survived in
  `notes/2.3.md`.
- [x] 2.4 No comment in the package tells port history. Check:
  `git grep -n -i 'semstreams\|pin\b\|#[0-9]' composition/cli` is empty.

## 3. Docs

- [x] 3.1 `docs/repository-map.md`: `composition/cli` leaves "Not yet present" and joins the present packages;
  `docs/admission-ledger.yaml` notes at the `composition` row (`consumer_purpose`, `known_risks`) and the ADR-100 row
  (`known_risks`) and ADR-100's port note name the package as ported; `docs/contract.md`'s Mermaid sentence points a
  consumer at the verbs. Check: `task docs:check`; `git grep -n 'composition/cli' docs` shows no "not yet" or
  "later".

## 4. Land

- [x] 4.1 `task verify` passes on a clean tree at the PR head; the PR body records `implemented-by:` and, after an
  approving record, `reviewed-by:`; it closes #919.
  Local `task verify` at `58a2093f`: every step passed but `ateam:doctor` (hook latency 104,319 us over the
  100,000 us ceiling, #803, host shared with three other lanes' verify runs at load 11-18); `task ateam:doctor` alone
  failed the same way 20 times (111,542-506,028 us). Evidence on #803 (comment 7600019663); CI's `Checks` runs the
  same gate. Approving record by codex (gpt-6-astra, high) at `ed9db315`, whose own `task verify` at that commit
  exited 0, `ateam:doctor` included.
- [x] 4.2 Sync `specs/composition-validation/spec.md` into `openspec/specs/composition-validation/spec.md`, checked
  against the code, and archive the change as the last content commit. Check: `task spec:check`.
