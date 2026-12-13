# Tasks: fix-961-nats-version-check

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:e2f39debb8d3`:
  <https://github.com/C360Studio/semengine/pull/976#issuecomment-7673345935>

## 1. The check

- [x] 1.1 `internal/harness/contract` fails when the nats-server version in the pin's tag and the one `go.mod`
  requires differ, naming both values and both files, and fails when either cannot be read. Check: the contract test
  passes on the tree; the sensitivity test's fixture cases (raised image, raised `go.mod`, tag without a version,
  `go.mod` without the module) each fail with their expected fragments.
- [x] 1.2 Shown able to fail on the real tree: with `go.mod`'s nats-server raised by one patch release in a copy
  restored by checksum, the contract test fails naming both versions. Check: the failure output quoted in
  `notes/1.2.md`.
- [x] 1.3 The `AGENTS.md` row "One NATS image pin" and its `.agents/rules-index.md` row name the rule and the test.
  Check: `task ateam:doctor`; `task docs:check`.

- Evidence: `notes/1.2.md`; `task verify` on a clean tree at the PR head, recorded on the PR.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-961-nats-version-check` in one documents-only commit, syncing the
  `harness-boundaries` delta. Check: `task spec:check`.
