# Tasks: websocket-auth-822

One pull request, #1242 (`Closes #822`). Line numbers are at `1873a7ff`. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The check (`output/websocket`)

- [x] 2.1 `RegisterWithCredentialCheck`, sharing one registration with `Register` (`websocket.go:98`, `:125`). Check,
  seen to fail first: `TestRegisterRefusesNilCredentialCheck`; `Register`'s declaration tests pass unedited.
- [x] 2.2 The check as the first step of `serveUpgrade` (`client.go:110`). Check, seen to fail first, each output
  registered and built through a registry as a product does: `TestCredentialCheckGuardsUpgrade` on both inputs;
  `TestCredentialCheckComesBeforeReadiness`, with the bucket absent, gets 403 for a failed check and 503 for a passed
  one. `task mutate:check` with the check's answer ignored, and with the check moved after the view is attached.
- [x] 2.3 Build the default output through Register and verify that a foreign Origin with no credential still receives
  frames. The helper `newOutputWith` calls `create` directly today (`websocket_integration_test.go:133`); it builds
  through `Register` instead, which covers `TestSubjectFanOut` and its foreign `Origin` (`:451`). Check: that test
  passes, and `task mutate:check` with `Register` given a check that refuses makes it fail.

## 3. Documents

- [x] 3.1 The README's "Origins and authentication", "Readiness and closing" (403 for a failed check, 503 for a passed
  one), "One stream for every client" and "Known limits", `doc.go`, `docs/repository-map.md:103`,
  `docs/contract.md:200` and the `output/websocket` ledger row (contract line with the same readiness rule, known
  risk, tests). Check: `task docs:check`, `task ledger:diff`.
- [x] 3.2 The pull request body carries the release note: the new function, and that the default is unchanged.

## 4. Close

- [x] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
  Passed at `2c0842d9` (2027-01-01), on a clean tree 0 commits behind `origin/main`.
- [x] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.
