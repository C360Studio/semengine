# Proposal: metric-names-1095

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e75f4a335922

Track: `quick`. It adds no spec Requirement; one Requirement of `keyed-dispatch` changes the metric name it states.
Closes #1095. **Breaking.** No gate file changes.

## Why

graph-ingest counts entity writes in `semengine_datamanager_entities_updated_total`. There is no datamanager here; its
17 other metrics are `semengine_graph_ingest_*`. Six metrics of the worker pool that graph-ingest and graph-index share
have no `semengine_` prefix at all. An operator looking under the usual prefixes misses all seven.

`docs/contract.md` calls the metric names part of the contract and promises a dashboard definition and a test that
fails if a name disappears. Neither exists, so a refactor can rename a metric unnoticed.

## What changes

1. Seven metrics are renamed; labels, types and meanings stay. The table is in `notes/names.md`.
   - The counter becomes `semengine_graph_ingest_entities_updated_total`.
   - `dispatch_queue_wait_seconds`, `dispatch_processing_duration_seconds`, `dispatch_queue_depth`,
     `dispatch_inflight`, `dispatch_submitted_total` and `dispatch_completed_total` each gain the prefix, so the first
     becomes `semengine_dispatch_queue_wait_seconds`. The owner decided this on 2026-12-24
     ([comment](https://github.com/C360Studio/semengine/issues/1095#issuecomment-8033920719)).
2. One checked-in list of every metric name, `internal/smoke/testdata/metric_names.txt`, and an integration test that
   fails when the list and the running engine differ, in either direction. The test starts every component and service
   on one metrics registry and reads the names registered there, including metrics that have no value yet, which a
   scrape leaves out. A trial run took under 2 seconds and found every name in `notes/names.md` but the two `fusion`
   ones, which a consumer's own engine registers; the test builds one.
3. `docs/contract.md` links the list and says what the test checks. The dashboard sentence goes.

## Who breaks

Every file of six consumers' `main` was searched for the seven old names; commits are in `notes/names.md`.

- **semboids** reads the old counter in two tools. `cmd/sweep/main.go:498` needs it, so every measurement is invalid
  and the tool exits with status 3 until the constant changes. `scripts/qualification/load.py:43` builds it from a
  suffix. Its tests and its `ingest-telemetry` spec name it too. It is on alpha.16: nothing breaks until it upgrades.
- **No consumer reads a `dispatch_*` name.** semconnect holds them only in two saved scrapes of a SemStreams backend.
- semsource, semteams, semmachina and bbops name none of the seven. Dashboards kept elsewhere were not seen.

The release note, in the pull request body, lists the seven old and new names, says there is no overlap period, and
names the semboids lines to change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **All seven are renamed with no overlap period** (recommended). The other option publishes both names for a
  release; the old ones would then have to be removed after alpha.21, a second break.
- **The promise is kept with a list and a test, and the dashboard is dropped** (recommended). A dashboard covers only
  the metrics it draws, so the list does the job better. The other option cuts the promise, and renames go unnoticed.
- **The test also fails on a new name missing from the list** (recommended), so the list stays complete. The cost is
  one line for each new metric. The other option checks only for lost names.

## Impact

`processor/graph-ingest`, `internal/dispatch`, `internal/smoke`, `docs/contract.md`, `docs/admission-ledger.yaml` (one
line) and the `keyed-dispatch` spec. A component added later is checked only once the test's configuration starts it.
