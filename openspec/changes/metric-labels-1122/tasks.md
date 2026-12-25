# Tasks: metric-labels-1122

One pull request. Premises are at `main` `2ea57aca`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `internal/smoke/metric_names_integration_test.go:89-139`: the test compares name, type and label names. Check:
  seen to fail against the names-only list first.
- [ ] 1.2 `internal/smoke/testdata/metric_names.txt`: type and label names on each line. Check: 1.1 passes, and the lines
  agree with the collector constructors in the non-test Go files, read apart from the test.
- [ ] 1.3 The test shown able to fail with `task mutate:check` on a renamed label, a dropped label and a changed type,
  each on a metric with no value yet, and on a changed constant label. Check: the verdicts in `notes/1.md`.
- [ ] 1.4 Documents: `docs/contract.md:208-210`, `metric/README.md:82-87,178-196`, `metric/doc.go:43-57` and
  `internal/smoke/doc.go:16-18`. Check: `task docs:check`, and a search shows no engine code writing the six metrics.
- [ ] 1.5 The pull request body carries the release note: labels and types are now promised, and the six metrics.
- [ ] 1.6 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive metric-labels-1122` in one documents-only commit. Check: `task spec:check`.
