# Tasks: read-zero-duplicates-as-unset

One pull request. Premises are at `main` `321d46e7`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `main` with #1178 merged in (`7189e07c`), and the lines cited below and the modified Requirement checked again
  there: `notes/1.md`, "After #1178".
- [x] 1.2 `reconcileStreamConfig` (`config/stream_drift.go:259`): the window is compared and updated only when the parsed
  declared window is not zero, in place of the test for an empty string. Check, seen to fail first:
  `TestReconcileStreamConfig_ZeroDuplicatesIsUnset` over `0s`, `0`, `0d` and `-0s` reports no difference and keeps the
  observed window, alone and beside a changed `max_age`. Checks that pass before and after: `2m` and `-5h` are still
  reported.
- [x] 1.3 On a real server, seen to fail first, `TestEnsureStreams_ZeroDuplicatesKeepsLiveWindow`: a stream with a window
  of one hour keeps it under `0s`, also when `max_age` grows; a stream created with `0s` has the same window after the
  second run; neither run logs a difference in the window; `2m` sets it to 2 minutes.
- [x] 1.4 The new condition shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.5 `config/README.md` § Streams (zero is the same as left out and does not turn the check off), the
  `StreamConfig.Duplicates` comment (`config/streams.go:41`), the comments at `config/streams.go:400` and
  `config/stream_drift.go:256`, the `config` row of `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.6 Check: `task verify` passes on a clean tree (at `f5c2701a`, `main` at `ef7217fb` merged in;
  only this file changed after it).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1182#issuecomment-8106594413> (at `4a9b851a`).
- [x] 2.2 Archive: `openspec archive read-zero-duplicates-as-unset` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
