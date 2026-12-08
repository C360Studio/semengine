# Tasks: fix-871-readiness-under-load

One PR. Gates per code task: `task verify` on a clean tree. Tests first, each seen to fail before the code.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged at `sha256:5c6c8549551f` (PR #903 comment 7517669945), committed at `c3ad43c2`.

## 2. The staleness gauge

- [x] 2.1 `Gauges` gains `staleness_seconds`, registered by `registerShared` and set by `Set` as design D2 states (0
  when ready, `staleness_ms / 1000` when above 0, NaN otherwise, and NaN from construction until the first `Set`); the
  `readiness` help text as design D3 states. Test first: `TestGaugesProjectStaleness` (both gauge sets: the three
  cases of D2, the value gathered before any `Set`, known → ready → unknown on one set, and the `readiness` help
  naming `staleness_seconds`); the name list in
  `TestGauges_FullyQualifiedNamesPreserveTheWireContract` and the exact list in `TestRevisionGaugesExportTheRevisions`
  gain the staleness name. Premises: `graph/readiness/gauges.go:41-75,152-165`,
  `graph/index_status.go:84-108` (lines at the base commit). Check: `task verify`. Each case was seen to fail first: no
  series before the gauge, then one mutant per branch (no initial NaN, no ready branch, unknown as 0, milliseconds
  not seconds), each failing `TestGaugesProjectStaleness`.
- [x] 2.2 The `graph-readiness` spec delta of this change is true against 2.1's code and tests (names, values, test
  names). Check: `task spec:check`.

## 3. Docs

- [x] 3.1 The readiness-gauge lists in `processor/graph-ingest/README.md:246`, `processor/graph-index/README.md:268`
  and `processor/graph-embedding/README.md:246` add `staleness_seconds` and say what `readiness` and it each mean
  under load (design D3). Check: `task docs:check`.
- [x] 3.2 The branch is up to date with `origin/main` before the archive. `main` is still `3540c525`, this branch's
  base: #902 had not merged, so it merges `main` after this change, and any README it adds that lists the readiness
  gauges is #902's to update. Check: `git merge-base --is-ancestor origin/main HEAD`.

## 4. Archive

- [x] 4.1 After the approving review record: `openspec archive fix-871-readiness-under-load` and spec sync, in one
  commit touching only documents. Check: `task spec:check`.
