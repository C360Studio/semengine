# Tasks: graph-ingest-stops-last

One pull request, #1234. Line numbers are at `main` `2d249375`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [x] 1.1 The issue's case as an integration test, `TestSmoke_RuleWritesWhenStoppedUnderLoad`, and the order as a unit
  test, `TestComponentManagerStopsGraphIngestAfterTheComponentsThatWriteThroughIt`, both seen to fail on the unchanged
  code. Check: `notes/evidence.md`.
- [ ] 1.2 `service/component_manager.go:372-381`: graph-ingest gets its own place in the fixed order, after the store
  providers and before the rest. It is known by its factory, `graph.ResponderGraphIngest`, as `composition` knows it
  (`composition/analyze.go:368`), so any instance name works. Check: the tests of 1.1 pass.
- [ ] 1.3 `task mutate:check` on the order: graph-ingest known by its instance name, and graph-ingest placed before the
  store providers. Check: the verdicts in `notes/1.md`.
- [ ] 1.4 Documents that state the order: `service/README.md:299-300`, `service/doc.go:233-235`,
  `component/README.md:31`, the comments at `service/component_manager.go:34`, `:59` and `:114`, and the `service`
  ledger row (`docs/admission-ledger.yaml:3471`). Check: `task docs:check`, `task ledger:diff`.
- [ ] 1.5 The pull request body carries the release note. Check: the body.
- [ ] 1.6 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive graph-ingest-stops-last` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
