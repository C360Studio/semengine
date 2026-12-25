# Tasks: bound-search-graph-embedding-wait-712

One pull request. Premises are at `main` `be825038`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `processor/graph-query`: `askBoth` applies the one bound, the lesser of `query_timeout_ms` and
  `maxEmbeddingWait`, and its two callers stop passing a wait. Check, seen to fail first:
  `TestSearchGraphEmbeddingWaitBound`, a caller on natsclient's default timeout with `query_timeout_ms` 15000 and an
  embedding search that never answers. `TestMergedSearchEmbeddingWaitBound` and
  `TestSearchGraphMergeTimeoutKeepsWordAnswer` pass unchanged.
- [x] 1.2 Both wait tests are shown able to fail with `task mutate:check` on a wrong bound. Check: the verdicts in
  `notes/1.md`.
- [x] 1.3 The comments in `merge.go`, `textsearch.go`, `mergedsearch.go` and `doc.go`, the package `README.md` and
  `MIGRATION.md`, `.agents/skills/query-pattern/SKILL.md` where it states the wait, and the graph-query row of
  `docs/admission-ledger.yaml` state the one wait for both verbs. Check: `task docs:check`, and a search for
  `query_timeout_ms` finds no line saying `searchGraph` waits longer.
- [x] 1.4 The pull request body carries the release note. Check: the body.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `f5294f71`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `9f5d4037`:
  <https://github.com/C360Studio/semengine/pull/1133#issuecomment-8075280289>.
- [x] 2.2 Archive: `openspec archive bound-search-graph-embedding-wait-712` in one documents-only commit. Check:
  `task spec:check`.
