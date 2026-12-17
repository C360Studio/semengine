# Tasks: test-duration-arguments-988

One pull request. Each code task ends with `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:80c6c9a80f1f`:
  <https://github.com/C360Studio/semengine/pull/1065#issuecomment-7817782386>

## 1. The places and the check

- [x] 1.1 `isFailingCall` and `isRapidCheck` see a call in parentheses. Check: a new case in each sensitivity test fails
  before the change and passes after it.
- [x] 1.2 `AwaitNoStacks` and `AwaitNativeDeliveryBlocked` take no duration, and their 30 callers follow. Check:
  `TestAwaitNoStacksReportsAGoroutineThatStays` still reports the stacks when the caller's context ends.
- [x] 1.3 Every other place outside `natsclient` takes the form of its case. Before a limit goes, the awaited call is
  read for a shorter limit of its own. Check: `notes/places.md` gives each place's case, `notes/1.3.md` the limits found.
- [x] 1.4 `natsclient`, in a commit of its own, the same way; `within` loses its unused duration.
- [x] 1.5 `docs/testing.md` says the check cannot see a duration argument, and why. Check: `task docs:check`.
- [x] 1.6 Review round 1: eight NATS waits take the context form they have, and the test of a semantic retry's Nak no
  longer passes on `AckWait`. Check: a search of every test file for `Request`, `FlushTimeout` and `FetchMaxWait` finds
  only the two short polling fetches; `notes/1.3.md`. Record:
  <https://github.com/C360Studio/semengine/pull/1065#issuecomment-7819486105>

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL.
  <https://github.com/C360Studio/semengine/pull/1065#issuecomment-7820676402>
- [x] 2.2 Archive in one documents-only commit. Check: `task spec:check`.
