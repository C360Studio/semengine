# Tasks: test-history-strings-630

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 Change the places in `notes/sites.md`, and the ledger line that names `pkg/retry/reviewer_retry_probe_test.go`.
  Check: a syntax-tree comparison of each changed file with `main` differs only at the listed places, and the tests
  and subtests that run are the same in number, differing only in the listed names; both outputs are on the pull
  request.
- [x] 1.2 Add the table, with an example for each case, to `docs/testing.md` under "Names and failure messages".
  Check: `task docs:check`.
- [x] 1.3 `task verify` passes on a clean tree. Check: the commit and result on the pull request.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1058#issuecomment-7808825445>.
- [x] 2.2 Archive: `openspec archive test-history-strings-630` in one documents-only commit. Check: `task spec:check`.
