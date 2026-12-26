# Tasks: cap-graphql-query-tokens

One pull request. Premises are at `main` `924bb859`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Merge `main` with #1179 in it, and confirm the lines cited below and the modified Requirement still read as
  here.
  Hold: #1179 merges first
- [ ] 1.2 `prepare` (`gateway/graph-gateway/execute.go:97`) parses with `parser.ParseQueryWithTokenLimit` and validates
  in a second call. Check, seen to fail first: `TestQueryTokenLimit`, through the mounted route: 2,001 tokens answer 400
  naming 2000, with no `data` and no request to the graph; exactly 2,000 are served; a comment counts; the bytes of a
  long string argument do not.
- [ ] 1.3 The gateway's own comparison of fields with one name replaces the library rule `OverlappingFieldsCanBeMerged`.
  It runs only when the other rules pass, so nesting is no deeper than the schema. Check, seen to fail first:
  `TestSlowestCheckAnswers`, the slowest query of `notes/measurements.md`, answers. Check against the library's rule as
  the oracle: `TestFieldConflictsMatchLibrary`, over generated queries with aliases, arguments and fragments and over
  named cases of each kind of conflict, refuses the same queries.
- [ ] 1.4 `collect` (`gateway/graph-gateway/execute.go:141`) reads a fragment once in one selection. Check, seen to fail
  first: `TestRepeatedFragmentsAnswer`, 100 fragments that each name the next one five times, answers. A fragment
  skipped by `@skip` and then named again is still read.
- [ ] 1.5 The time of each query in `notes/measurements.md` measured again, and the slowest found under the cap. Check:
  the table there.
- [ ] 1.6 The new conditions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.7 `README.md`, `MIGRATION.md` and `doc.go` of the package, `docs/repository-map.md`, and the ledger row. Check:
  `task docs:check`.
- [ ] 1.8 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive cap-graphql-query-tokens` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
