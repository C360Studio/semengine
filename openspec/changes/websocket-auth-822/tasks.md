# Tasks: websocket-auth-822

One pull request, #1242 (`Closes #822`). Line numbers are at `1873a7ff`. No task changes a gate file.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 2. The check (`output/websocket`)

- [ ] 2.1 `RegisterWithCredentialCheck`, sharing one registration with `Register` (`websocket.go:98`, `:125`). Check,
  seen to fail first: `TestRegisterRefusesNilCredentialCheck`; `Register`'s declaration tests pass unedited.
- [ ] 2.2 The check as the first step of `serveUpgrade` (`client.go:110`), and the `refused` error type
  (`metrics.go:27`). Check, seen to fail first, each output registered and built through a registry as a product does:
  `TestCredentialCheckGuardsUpgrade` on both inputs and `TestCredentialCheckComesBeforeReadiness`. `TestSubjectFanOut`,
  which connects with a foreign `Origin` and no credential (`websocket_integration_test.go:451`), passes unedited.
  `task mutate:check` with the check's answer ignored, and with the check moved after the view is attached.

## 3. Documents

- [ ] 3.1 The README's "Origins and authentication", "One stream for every client", metrics table and "Known limits",
  `doc.go`, `docs/repository-map.md:103`, `docs/contract.md:200` and the `output/websocket` ledger row (contract line,
  known risk, tests). Check: `task docs:check`, `task ledger:diff`.
- [ ] 3.2 The pull request body carries the release note: the new function, the new metric label value, and that the
  default is unchanged.

## 4. Close

- [ ] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.
