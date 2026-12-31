# Tasks: stream-wait-reason-1125

One pull request, #1230. Line numbers are at `main` `643b2c52`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `internal/resource/watcher.go:29-38`: the pause between checks can double up to a limit; unset, it stays fixed,
  so the three present callers wait as before. Check, seen to fail first: exact pauses on the fake clock in
  `watcher_test.go`.
- [ ] 1.2 `internal/resource`: the shared stream wait, 30 lookups, 100 ms apart at first and at most 2 s. Check, on the
  fake clock with a stand-in for the lookup: the last lookup's error is the one reported when they run out, the error
  names the stream and matches `errs.ErrStorageUnavailable`; a wait its context ended matches the context's error and
  the last completed lookup's; the number of lookups and the total time equal today's.
- [ ] 1.3 `processor/rule/input.go:209-252` and `storage/objectstore/component.go:421-482` use it, and their loops go.
  Check, seen to fail first, one integration test each: `Start` on a server without the stream, its context cancelled
  once the server has received a second lookup, returns an error matching `context.Canceled` and
  `jetstream.ErrStreamNotFound`.
- [ ] 1.4 Documents: `processor/rule/docs/operations.md:321`, `storage/objectstore/README.md:110`, and the three ledger
  rows. Check: `task docs:check`, `task ledger:diff`.
- [ ] 1.5 Each new assertion shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.6 The pull request body carries the release note: the new error text and the two changes at start.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive stream-wait-reason-1125` in one documents-only commit. Check: `task spec:check`.
