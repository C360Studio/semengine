# Tasks: limit-gateway-answer-size

One pull request, #1195. Premises are at `main` `bf603ced`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `Config` (`gateway/graph-gateway/config.go:22`) gains `max_response_bytes`, with its default, its check in
  `Validate` and its schema entry (D4). Check, seen to fail first: the configuration row of the design's table.
- [ ] 1.2 `complete` (`gateway/graph-gateway/execute.go:204`) writes the encoded answer and stops at the limit, and
  the handler (`serveGraphQL`, `gateway/graph-gateway/component.go:149`) answers 400 (D1 to D3). Check, seen to fail
  first: the rows on the limit and on stopping; the rows on unchanged answers and misfits still pass.
- [ ] 1.3 `prepare` (`gateway/graph-gateway/execute.go:100`) stops collecting errors at the limit (D5). Check, seen to
  fail first: the row on lists of errors.
- [ ] 1.4 The new conditions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.5 The queries of `notes/measurements.md` measured again on the change. Check: the table there.
- [ ] 1.6 `README.md`, `MIGRATION.md` and `doc.go` of the package, `docs/repository-map.md`, and the ledger row.
  Check: `task docs:check`.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive limit-gateway-answer-size` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
