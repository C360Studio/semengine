# Tasks: limit-gateway-answer-size

One pull request, #1195. Premises are at `main` `bf603ced`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `Config` (`gateway/graph-gateway/config.go:22`) gains `max_response_bytes`, with its default, its check in
  `Validate` and its schema entry (D4). Check: the configuration row of the design's table. Its test was written with
  the key and not seen to fail first; two mutation checks show that it can.
- [x] 1.2 `execute` (`gateway/graph-gateway/execute.go:58`) resolves the root field first, then `complete`
  (`gateway/graph-gateway/execute.go:204`) writes the encoded answer and stops at the limit; the handler
  (`serveGraphQL`, `gateway/graph-gateway/component.go:149`) counts the errors after `classify` and answers the size
  refusal (D1 to D3). Check, seen to fail first: the rows of the design's table on the limit, on an argument refusal (its
  limit below the error), on a late value that does not fit and on a limit of 1. Shown able to fail only by mutation
  checks: the row on stopping, and that a refused argument drops the data. The rows on unchanged answers still pass.
- [x] 1.3 `prepare` (`gateway/graph-gateway/execute.go:100`) counts each encoded error and stops at the limit (D5).
  Check, seen to fail first: the row on the list of errors, at exactly the limit and one byte less. Shown able to fail
  only by a mutation check: its part of the row on stopping.
- [x] 1.4 The new conditions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.5 The queries of `notes/measurements.md` measured again on the change. Check: the table there.
- [x] 1.6 `README.md`, `MIGRATION.md` and `doc.go` of the package, `docs/repository-map.md`, and the ledger row. Check:
  `task docs:check`.
- [x] 1.7 Check: `task verify` passes on a clean tree, again after the review fixes (the commit is in the pull request).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1195#issuecomment-8120687794>.
- [x] 2.2 Archive: `openspec archive limit-gateway-answer-size` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
