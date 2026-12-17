# Tasks: test-1013-slow-tests

One PR. Gates: each package's integration tests, then `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:74ffcd6f5ea4`:
  <https://github.com/C360Studio/semengine/pull/1064#issuecomment-7815524519>

## 1. The changes

- [x] 1.1 `TestSearchScorecard` asks four questions at a time. The decoding helpers get forms that return an error;
  no worker calls a `t` method that ends the test. Check: the four logged score lines equal those in
  `notes/measurements.md`.
- [x] 1.2 `awaitIndexed` reads the websocket stream before it waits for the index records; its comment says why.
  Check: `go test -race -tags=integration ./internal/smoke` passes.
- [x] 1.3 Each changed test is shown able to fail, recorded in `notes/failure-evidence.md`. For the scorecard: a wrong
  ranking, a refused question, and a reply with an unknown field. For the warm restart: the server's default
  `max_pending`, an index that never catches up, and a stream that never reaches the revision.
- [x] 1.4 A comment on #1013 gives each test's finding and its time before and after, with the host load. Check: the
  comment's URL: <https://github.com/C360Studio/semengine/issues/1013#issuecomment-7816485030>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `63c05c46` by codex (gpt-6.3-astra, medium):
  <https://github.com/C360Studio/semengine/pull/1064#issuecomment-7818114009>
- [x] 2.2 Archive: `openspec archive test-1013-slow-tests` in one documents-only commit. Check: `task spec:check`.
