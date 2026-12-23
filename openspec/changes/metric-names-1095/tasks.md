# Tasks: metric-names-1095

One pull request, #1105. Premises are at base `c9e50318`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `internal/smoke`: the name list and its test, with the counter under its new name in the list. Check, seen to
  fail first: the test names the new name as missing and the old one as unlisted.
- [ ] 1.2 `processor/graph-ingest/metrics.go:12`: the counter's subsystem is `graph_ingest`. The README and the tests
  in `entity_writes_test.go` and `metrics_registry_test.go` follow. Check: 1.1's test passes, and `git grep datamanager`
  prints only archived changes and this one.
- [ ] 1.3 `docs/contract.md`: link the list, say what the test checks, drop the dashboard. Check: `task docs:check`.
- [ ] 1.4 The list test shown able to fail on a lost, a renamed and an added name with `task mutate:check`. Check: the
  verdicts in `notes/1.md`.
- [ ] 1.5 The pull request body carries the release note: old name, new name, the semboids lines to change. Check: the
  body.
- [ ] 1.6 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive metric-names-1095` in one documents-only commit. Check: `task spec:check`.
