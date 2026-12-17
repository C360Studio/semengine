# Tasks: test-js-deadline-999

One pull request. Each code task ends with `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:14db39940e24`:
  <https://github.com/C360Studio/semengine/pull/1060#issuecomment-7807319258>

## 1. The helper, the places and the check

- [x] 1.1 `probe.WithoutDefaultTimeout` in `internal/harness/probe`. Its comment names the `nats.go` behaviour at
  v1.56.0, the flush and restart reasons, the limits it does not remove, and #999. Check: a test that its context has a
  deadline later than any `go test -timeout` the repository sets, and ends with its parent and with its cancel.
- [x] 1.2 The 169 places take the helper and the 16 fake-clock places carry a reason. Check: `notes/1.2.md` lists every
  place by case; the counts match the proposal or the note says what changed on `main`.
- [x] 1.3 `TestNoOwnDeadlineInTests` counts an hour like any other limit (`isHourFallback` goes) and
  `ownDeadlineRecord` stays empty. Check: the sensitivity test refuses both hour forms and passes the helper and a
  marked hour; on the real tree, one place put back to the bare hour fails naming it (`notes/1.3.md`).
- [x] 1.4 `docs/testing.md` (the check's description and row 2 of the table), the `.agents/rules-index.md` row and the
  developer contract's "under an hour" match the check. Check: `task docs:check`, `task ateam:doctor`.

Evidence: `notes/1.2.md` (169 + 16 places, unchanged after `main` at `a5a7cc50` was merged; every one of the 169
measured at that tree) and `notes/1.3.md` (the check and the helper shown able to fail). `docs/repository-map.md` names
the helper too. The `task verify` result at the reviewed head is in the pull request description.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. APPROVE at `704758ec` by codex
  (gpt-6.3-astra, medium): <https://github.com/C360Studio/semengine/pull/1060#issuecomment-7813808307>
- [x] 2.2 Archive in one documents-only commit. Check: `task spec:check`.
