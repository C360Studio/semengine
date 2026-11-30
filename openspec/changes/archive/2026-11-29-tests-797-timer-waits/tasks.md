# Tasks: tests-797-timer-waits

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`. Under hold-my-beer the judge ruled instead: `Judged-by:` in `proposal.md`.

## 2. Change

- [x] 2.1 graph-query's request spies publish their marker. Each is shown able to fail: a product change sending
  the request the spy forbids fails `TestGlobalSearchPassesWordIndexRefusals` (alias), `TestEntityByAlias` (entity)
  and `TestCountsReadOnePage` (outgoing).
- [x] 2.2 The settlement helpers declare `ack_wait` 2s. Shown able to fail: graph-ingest acknowledging without its
  applied-sequence record fails `TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck`.
- [x] 2.3 #797 records, per test, the timer behind each wait that is not shortened and why.
- [x] 2.4 PR #801 records the `test:integration` time of a CI run before and after (PR comment 7259989105:
  792s against 857s to 1101s on `main`).

## 3. Land

- [x] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
