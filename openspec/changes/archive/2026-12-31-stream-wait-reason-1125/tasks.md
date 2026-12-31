# Tasks: stream-wait-reason-1125

One pull request, #1230. Line numbers are at `main` `643b2c52`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `internal/resource`, a new file: the shared stream wait on `pkg/retry.Do` (`pkg/retry/retry.go:61-156`), with
  `Start`'s context passed to each lookup. `Do` wraps the last error when the attempts run out (`:155`) but returns only
  the context's when it ends (`:105`, `:121`, `:140`), so the wait keeps the last independent failure itself.
- [x] 1.2 Unit tests of 1.1 on the fake clock, with a stand-in for the lookup. Each case also checks that the lookup got
  the caller's context.
  - Schedule: 30 lookups, at exactly the times today's loop makes them.
  - Lookups run out, each with its own error: the error names the stream, matches the last one and not the one before,
    matches `errs.ErrStorageUnavailable`, and is transient.
  - **An interrupted lookup keeps the earlier cause:** the first lookup says the stream is missing, and the second
    returns only when the context ends, with the context's error. Once by cancellation and once by a deadline, the
    error matches both the context's error and `jetstream.ErrStreamNotFound`.
  - The context ends during a pause: the same two matches.
  - The first lookup is the interrupted one: the error matches the context's and names no other cause.
  - A lookup that times out by itself while the context is live counts as a cause, although its error is also
    `context.DeadlineExceeded`: a later cancellation reports both.
- [x] 1.3 `processor/rule/input.go:209-252` and `storage/objectstore/component.go:421-482` use it, and their loops go.
  Check, seen to fail first, one integration test each: `Start` on a server without the stream, its context cancelled
  once the server has received a second lookup, returns an error matching `context.Canceled` and
  `jetstream.ErrStreamNotFound`.
- [x] 1.4 Documents: `processor/rule/docs/operations.md:321`, `storage/objectstore/README.md:110`, and the three ledger
  rows. Check: `task docs:check`, `task ledger:diff`.
- [x] 1.5 Each new assertion shown able to fail with `task mutate:check`, among them a wait that lets an interrupted
  lookup replace the earlier cause, and one that drops the cause. Check: the verdicts in `notes/1.md`.
- [x] 1.6 The pull request body carries the release note: the new error text, and nothing else.
- [x] 1.7 Check: `task verify` passes on a clean tree. Passed at `d72a5233`.
- [x] 1.8 Review round 1, <https://github.com/C360Studio/semengine/pull/1230#issuecomment-8260622830>: the error names
  its component and operation again, when the lookups run out and when there is no JetStream context. Check, seen to
  fail first: `TestWaitForStream_LookupsRunOut`, `TestNoJetStreamNamesTheProcessor`,
  `TestNoJetStreamNamesTheComponent`. The two documents say "up to 30", tell the context's end from lookups running out,
  and give causes as possibilities. `notes/1.md` names the commit its evidence was taken at, and how.
- [x] 1.9 Check: `task verify` passes on a clean tree after round 1. Passed at `bb06c8cc`, `main` merged in.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head, `c5d06009`. Check: the record,
  <https://github.com/C360Studio/semengine/pull/1230#issuecomment-8261362312>.
- [x] 2.2 Archive: `openspec archive stream-wait-reason-1125` in one documents-only commit. Check: `task spec:check`.
