# Tasks: fix-916-stale-sentences

Gates per task: `task docs:check` for Markdown; `task verify` on a clean tree for a task that edits Go comments, the
script or the ledger.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Change

- [x] 2.1 The temporal responder is present: `processor/graph-query/README.md` and the `graph/query_verbs.go` doc
  comment. Check: `task verify`.
- [x] 2.2 `docs/repository-map.md`: graph-index-temporal row, tag range, releases paragraph, capability list read from
  `openspec/specs/`. Check: `task docs:check`.
- [x] 2.3 `docs/contract.md`: `/readyz` does not wait for the index builds and what shows them; `index_not_ready`
  splits rebuilding from a lost feed; the tier 0 row names area and time-range search. Check: `task docs:check`.
- [x] 2.4 graph-query is whole: `scripts/port-status.sh`, the query-pattern skill, the graph-query spec Purpose and
  the ledger's `known_risks`. Check: `task verify` (`task status -- --offline` shows graph-query ported).
- [x] 2.5 The smaller sentences: graph-query `MIGRATION.md`, `graph/README.md`, graph-index-spatial README,
  `graph/geo/geojson/doc.go`. Check: `task verify`.
- [x] 2.6 #893's five sentences: `component/README.md` reference row, the graph-lexical `Health` comment, the
  `component/port_kv.go` writer comment, the `internal/keycase` users in `docs/repository-map.md`, and the
  `new-payload` skill's optional interfaces. Check: `task docs:check` and `task ateam:doctor`, then `task verify`.
- [x] 2.7 Review round 1 (PR #925 comment 7563712544): `index_not_ready` names failed work awaiting repair as a cause
  beside the rebuild and a lost feed, in `docs/contract.md`, the graph-index row of `docs/repository-map.md` and the
  query-pattern skill; `.gitkeep` leaves the capability list. Check: `task verify`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
