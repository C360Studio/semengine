# Tasks: test-955-recreate-deleted-data

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Survey

- [ ] 1.1 Classify each integration-test call site that deletes a stream, bucket or object store by name: whether
  anything creates the name again after the delete, and what the test needs from the recreated name. Check: the
  table in `notes/survey.md`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-955-recreate-deleted-data` in one documents-only commit. Check:
  `task spec:check`.
