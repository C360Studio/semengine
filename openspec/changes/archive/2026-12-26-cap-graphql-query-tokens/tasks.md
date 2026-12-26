# Tasks: cap-graphql-query-tokens

One pull request. Premises are at `main` `924bb859`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 Merge `main` with #1179 in it, and confirm the lines cited below and the modified Requirements still read as
  here.
- [x] 1.2 `go.mod` and `go.sum` move gqlparser to v2.5.67. Check: `task tidy:check` and `task vuln`; and, seen to fail
  first, `TestPredicatesAcceptOneValue`: `predicates` given as a variable holding one string asks for that one predicate.
- [x] 1.3 `prepare` (`gateway/graph-gateway/execute.go:97`) parses with `parser.ParseQueryWithTokenLimit` and validates
  in a second call. Check, seen to fail first: `TestQueryTokenLimit`, through the mounted route: 251 tokens answer 400
  naming 250, with no `data` and no request to the graph; exactly 250 are served; a comment counts; the length of a
  string argument does not.
- [x] 1.4 `collect` (`gateway/graph-gateway/execute.go:141`) reads a fragment once in one selection. Check, seen to fail
  first: `TestRepeatedFragmentRead`: with 7 fragments that each name the next one five times, `collect` gathers the last
  field once, not 78,125 times; with 14, which would need about 48 GB before the fix, the query is answered. A fragment
  left out by `@skip` and then named again is still read.
- [x] 1.5 The queries of `notes/measurements.md` at 250 tokens measured again on the change. Check: the table there.
- [x] 1.6 The new conditions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.7 `README.md`, `MIGRATION.md` and `doc.go` of the package, `docs/repository-map.md`, and the ledger row, which
  names the gqlparser version. Check: `task docs:check`.
- [x] 1.8 Check: `task verify` passes on a clean tree (at `78a5e31d`, with `main` at `7189e07c` merged in).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1185#issuecomment-8105614265>.
- [x] 2.2 Archive: `openspec archive cap-graphql-query-tokens` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
