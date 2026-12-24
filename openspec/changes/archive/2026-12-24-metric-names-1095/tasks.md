# Tasks: metric-names-1095

One pull request, #1105. Premises are at `main` `f14811fd`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `internal/smoke`: the name list and its test, with all seven metrics under their new names in the list. Check,
  seen to fail first: the test names the seven new names as missing and the seven old ones as unlisted.
- [x] 1.2 `processor/graph-ingest/metrics.go:12`: the counter's subsystem is `graph_ingest`. The README and the tests
  in `entity_writes_test.go` and `metrics_registry_test.go` follow. Check: `git grep datamanager` prints
  only archived changes and this one.
- [x] 1.3 `internal/dispatch/keyed_pool.go:363-416`: the six pool metrics, and the keys they are registered under, take
  the `semengine_` prefix. `doc.go:77-80`, `keyed_pool_test.go` and the `internal/dispatch` row of
  `docs/admission-ledger.yaml` (line 2416) follow. Check: 1.1's test and `go test ./internal/dispatch` pass, and a
  search for the six names without the prefix prints only archived changes, this one, and `openspec/specs`, which the
  archive updates.
- [x] 1.4 `docs/contract.md`: link the list, say what the test checks, drop the dashboard. Check: `task docs:check`.
- [x] 1.5 The list test shown able to fail on a lost, a renamed and an added name with `task mutate:check`. Check: the
  verdicts in `notes/1.md`.
- [x] 1.6 The pull request body carries the release note: the seven old and new names, no overlap period, the semboids
  lines to change. Check: the body.
- [x] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1105#issuecomment-8036571242>.
- [x] 2.2 Archive: `openspec archive metric-names-1095` in one documents-only commit. Check: `task spec:check`.
