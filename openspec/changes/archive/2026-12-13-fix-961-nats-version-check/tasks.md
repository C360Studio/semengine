# Tasks: fix-961-nats-version-check

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  First judged by codex (gpt-6.3-astra, high) at `sha256:e2f39debb8d3`
  (<https://github.com/C360Studio/semengine/pull/976#issuecomment-7673345935>); the review at `ffe3ab03`
  (<https://github.com/C360Studio/semengine/pull/976#issuecomment-7674226666>) changed the test's package, so the
  proposal is judged again. Judged by codex (gpt-6.3-astra, high) at `sha256:96019e18ad7e`:
  <https://github.com/C360Studio/semengine/pull/976#issuecomment-7674309515>

## 1. The check

- [x] 1.1 A test in `internal/harness/toolcheck` fails when the nats-server version in the pin's tag and the one
  `go.mod` requires differ, or when either cannot be read, and every failure names both files with each side's
  version or read error; `toolcheck/doc.go` lists its two reads. Check: the test passes on the tree; the sensitivity
  test's fixture cases (raised image, raised `go.mod`, pre-release on one side, tag without a version, `go.mod`
  without the module, unparsable `go.mod`) each fail naming both sides.
- [x] 1.2 Shown able to fail on the real tree: with `go.mod`'s nats-server raised by one patch release in a copy
  restored by checksum, the test fails naming both versions; `scripts/tools-changed.sh` runs the tool tests for a
  diff of `go.mod` alone and of the pin file alone. Check: the failure output quoted in
  `notes/1.2.md`.
- [x] 1.3 The `AGENTS.md` row "One NATS image pin" and its `.agents/rules-index.md` row name the rule and the test.
  Check: `task ateam:doctor`; `task docs:check`.

- Evidence: `notes/1.2.md`; `task verify` on a clean tree at the PR head, recorded on the PR.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `1a6f71b9` by codex (gpt-6.3-astra, high), round 2 after a REQUEST CHANGES at `ffe3ab03`:
  <https://github.com/C360Studio/semengine/pull/976#issuecomment-7675318373>
- [x] 2.2 Archive: `openspec archive fix-961-nats-version-check` in one documents-only commit, syncing the
  `harness-boundaries` delta. Check: `task spec:check`.
