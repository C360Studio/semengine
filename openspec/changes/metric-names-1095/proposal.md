# Proposal: metric-names-1095

Approved-by:

Track: `quick`. It adds no spec Requirement: `docs/contract.md` already makes the promise, and this keeps it.
Closes #1095. **Breaking.** No gate file changes.

## Why

graph-ingest counts entity writes in `semengine_datamanager_entities_updated_total`. There is no datamanager here; its
17 other metrics are `semengine_graph_ingest_*`. An operator looking under that prefix misses the write count.

`docs/contract.md` calls the metric names part of the contract and promises a dashboard definition and a test that
fails if a name disappears. Neither exists, so a refactor can rename a metric unnoticed.

## What changes

1. The counter becomes `semengine_graph_ingest_entities_updated_total`. The old name is not kept beside it.
2. One checked-in list of every metric name, `internal/smoke/testdata/metric_names.txt`, and an integration test that
   fails when the list and the running engine differ, in either direction. The test starts every component and service
   on one metrics registry and reads the names registered there, including metrics that have no value yet, which a
   scrape leaves out. A trial run took under 2 seconds and found every name in `notes/names.md` but the two `fusion`
   ones, which a consumer's own engine registers; the test builds one.
3. `docs/contract.md` links the list and says what the test checks. The dashboard sentence goes.

## Who breaks

Read at each consumer's `main` on 2026-12-23; commits in `notes/names.md`.

- **semboids** reads the old name in two tools. `cmd/sweep/main.go:498` needs it, so every measurement is invalid and
  the tool exits with status 3 until the constant changes. `scripts/qualification/load.py:43` builds it from a suffix.
  Its tests and its `ingest-telemetry` spec name it too. It is on alpha.16, so nothing breaks until it upgrades.
- **semteams** has a Grafana dashboard on `semstreams_datamanager_*` names, which SemEngine never published.
- semsource, semconnect, semmachina and bbops do not read it. Dashboards kept outside the repositories were not seen.

## Names this does not change

Six metrics carry no `semengine_` prefix: `dispatch_queue_wait_seconds`, `dispatch_processing_duration_seconds`,
`dispatch_queue_depth`, `dispatch_inflight`, `dispatch_submitted_total` and `dispatch_completed_total`. No consumer
read names them. Renaming them is the owner's call and is not part of this approval; the list records them as they are.
`notes/names.md` has the full list, and the names whose second part is a shared library or service, not a component.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The counter is renamed with no overlap period** (recommended). The other option publishes both names for a
  release; the old one would then have to be removed after alpha.21, a second break.
- **The promise is kept with a list and a test, and the dashboard is dropped** (recommended). A dashboard covers only
  the metrics it draws, so the list does the job better. The other option cuts the promise, and renames go unnoticed.
- **The test also fails on a new name missing from the list** (recommended), so the list stays complete. The cost is
  one line for each new metric. The other option checks only for lost names.

## Impact

`processor/graph-ingest` (`metrics.go`, `README.md`, two tests), `internal/smoke`, `docs/contract.md`. A component
added later is checked only once the test's configuration starts it.
