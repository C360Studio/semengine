# Notes: the survey for #955

## What makes a site exposed

The server deletes a stream by renaming its directory to a dot-prefixed name and removing that in the background.
While an earlier deletion of the same name is still being removed, the rename fails, the server ignores the failure,
and the files stay where the next stream of that name finds them (`nats-server` `filestore.go` `fileStore.Delete`,
`stream.go` "Ignore errors."; read for #953 at 2.15.0 and 2.15.3). The shared server's reset purges and deletes every
stream it lists before each test, so a test's own delete of a name an earlier test also used can collide with the
reset's.

The reset cannot clean up after a test's own delete. It purges only the streams `StreamNames` lists
(`internal/harness/natsfixture/shared.go:117-151` at `9525bf3d`), and a deleted stream is not listed even when its files
stay. The probe for #948 recorded zero streams and zero bytes after an obstructed delete and still recovered the old
data. So the deleted data reaches whichever stream of that name is created next, later in the same test or in a later
test of the package.

Reuse counts over the package server's whole life, a repeated run of the same test (`go test -count`) included. A site
is exposed when the name holds data at the delete and another test, or this one, can open the name again, unless the
survey shows the recovered data cannot change any result. Every fixed name in this survey is opened again by another
test in its package or by a repeated run. A site is not exposed when the name is empty at the delete, generated unique
for the server's life, or created again before the test ends and unaffected in that test (the reset then lists the
recreated stream and purges it).

## Count

At `9525bf3d`, `git grep` finds 43 direct calls to `DeleteStream`, `DeleteKeyValue`, `DeleteObjectStore` or
`DeleteKeyValueBucket` in files matching `*integration_test.go`. Two are outside this survey: #953's
`processor/graph-ingest/applied_sequence_integration_test.go:139`, which runs on its own server, and the fixture's
`internal/harness/natsfixture/shared_integration_test.go:312`, which deletes a `LEFTOVER` stream it has just checked
holds no message. That leaves 41 sites, listed below; graph-index's `deleteBucket` helper is one of them, with its four
callers under it.

## How a site was checked

Each site was read on `origin/main` at `9525bf3d`. Two `go test -overlay` probes (local only, removed):

- **State at the delete.** Before every delete, a copy logs the stream's message count and last sequence. The 14
  packages with a delete site in a `_integration_test.go` file ran once under `-tags integration`, and every package
  passed. The "Held" column quotes `msgs`/`last` from that run. Where this branch already purged before the delete,
  `msgs` reads 0 and `last` shows what had been written. `pkg/graphview` (file `integration_test.go`) and natsclient
  were not in that run: their "Held" entries come from the code, and graphview's from the cross-test probe below.
- **Planted leftover.** A copy plants a non-empty dot-prefixed directory for the stream in the package's shared
  container just before the delete. That puts the server in the failed-rename state at once, as the fixture's own
  `TestSharedServerAndReset`, "deleted stream files still being removed", does. The container is found by the port the
  test's connection uses. For the same-test case, the deleting test runs alone. For the cross-test case, the deleting
  test runs and then, through the ordinary reset, a later test that creates the name (`-count=2` puts the pair in that
  order).

## Sites

`Delete` is the line on `origin/main`. "Again" says whether anything creates the name again before the test ends. A
delete shared by several tests or subtests (a helper, a closure, a loop) is classified once for each invocation: its
row is purged when any invocation leaves a populated name deleted.

| Delete | Test | Held (msgs/last) | Again | Disposition |
| --- | --- | --- | --- | --- |
| `graph/embedding/storage_integration_test.go:158` | history buckets | n/a | no | leave: package-lifetime counter names each |
| `graph/embedding/vector_cache_integration_test.go:175` | `TestVectorCacheRunReportsLostWatch` | 3/3 | no | **purge** |
| `graph/embedding/worker_integration_test.go:120` | `TestWorkerRunReportsLostWatch` | 1/2 | no | **purge** |
| `graph/follower/follower_integration_test.go:793` | `TestFollowerDeclaresLostFeed/deleted` | 1/1 | no | **purge** |
| same line | `TestFollowerDeclaresLostFeed/deleted_and_recreated` | 1/1 | yes | covered by the same purge |
| `graph/kvcatalog/storage_report_integration_test.go:196` | storage report | 0/0 | no | leave: empty |
| `natsclient/client_integration_test.go:72` | bucket operations | data | no | leave: a repeated run puts the same key and value before it reads |
| `pkg/graphview/integration_test.go:322` | `TestRunReportsLostWatch` | 1 entry (`alpha`) | no | **purge** (a later test's bucket holds it) |
| `output/websocket/state_integration_test.go:441` | `TestWatchLossClosesAndRecovers` | 0/1 (purged) | yes | **purge** (same test fails) |
| `output/websocket/state_integration_test.go:546` | `TestWatchLossStopsSnapshotDelivery` | 80/80 | no | **purge** (later test fails) |
| `processor/graph-clustering/component_integration_test.go:358` | `TestStopLeavesNothing` | 0/0 | yes | leave: empty |
| `processor/graph-clustering/publication_integration_test.go:234` | `TestLostFeedStopsPublication` | 2/2 | no | **purge** |
| `processor/graph-clustering/publication_integration_test.go:412` | `TestPersistentPublicationFailureIsStuck` | 0/0 | yes | leave: empty |
| `processor/graph-clustering/publication_integration_test.go:488` | `TestStopWaitsForTick` | 0/0 | no | leave: empty |
| `processor/graph-embedding/embedder_integration_test.go:29` | `TestEmbedderClosedOnStop` | no stream | no | leave: nothing to delete |
| `processor/graph-embedding/hop1_integration_test.go:520` | lifecycle suite | 0/0 | yes | leave: empty |
| `processor/graph-embedding/withhold_integration_test.go:242` | `TestHealthNamesLostCacheWatch/before_the_first_build` | 1/1 | no | **purge** in `loseIndex` (later test fails) |
| same line | `TestHealthNamesLostCacheWatch/after_the_first_build` | 1/2 | yes | covered by the same purge |
| `processor/graph-embedding/worker_integration_test.go:205` | `TestHealthNamesLostWorkerWatch` | 1/2 | yes | leave: probe passed; reset purges |
| `processor/graph-index-spatial/lifecycle_integration_test.go:81` | lifecycle suite | 0/0 | yes | leave: empty |
| `processor/graph-index-temporal/lifecycle_integration_test.go:82` | lifecycle suite | 0/0 | yes | leave: empty |
| `processor/graph-index/index_integration_test.go:464` | failed write, repair | 0/0 | yes | leave: empty |
| `processor/graph-index/index_integration_test.go:524` | failed write after the latch | 0/0 | yes | leave: empty |
| `processor/graph-index/index_integration_test.go:578` | `TestErrorCountCountsOutcomesNotOperations` | 0/0 | no | leave: empty |
| `processor/graph-index/lifecycle_integration_test.go:105` | lifecycle suite | 0/0 | yes | leave: empty |
| `processor/graph-index/lifecycle_integration_test.go:500` | failed write and its repair | 0/0 | yes | leave: empty |
| `processor/graph-index/query_integration_test.go:257` | `TestMinRevisionBoundary/refusal-before-reads` | 2/2, 1/1, 1/1, 5/5, 1/1 | no | **purge** (five index buckets) |
| `processor/graph-index/query_integration_test.go:282` | `TestMinRevisionBoundary/not-ready-first` | 0/0 | no | leave: empty |
| `processor/graph-index/query_integration_test.go:827` | `TestQueriesAreRefusedWhileTheFeedIsLost` | 1/1 | no | **purge** |
| `processor/graph-index/record_rules_integration_test.go:166` | `deleteBucket`, four callers below | | | **purge in the helper** |
| ↳ `record_rebuild_integration_test.go:94` | `TestRestartRebuildsRecreatedIndexBucket` | 0/12 (purged) | yes | covered by the helper |
| ↳ `record_rebuild_integration_test.go:172` | `TestDeletingRecordsRebuildsEveryEntity` | 0/4 (purged) | yes | covered (same test fails) |
| ↳ `record_rules_integration_test.go:284` | `TestRestartWithoutRecordsListsOnce` | 0/6 (purged) | yes | covered (same test fails) |
| ↳ `record_rules_integration_test.go:446` | `TestRecordBucketDeletedWhileRunningWithholds` | 0/2 (purged) | yes | covered by the helper |
| `processor/graph-ingest/health_integration_test.go:118` | `TestIntegration_LoopEndedByStreamRecreatedStaysUnhealthy` | 0/0 | yes | leave: empty |
| `processor/graph-lexical/bodies_integration_test.go:89` | `TestUnreadBodyCountedThenRepairedOnObjectStore` | 0/0 | yes | leave: empty |
| `processor/graph-lexical/lifecycle_integration_test.go:83` | lifecycle suite | 0/0 | yes | leave: empty |
| `processor/graph-query/localsearch_integration_test.go:889` | `TestLocalSearchAfterWatchLoss` | 3/3 | yes, twice | **purge** |
| `processor/graph-query/localsearch_integration_test.go:1088` | `TestCommunityViewLogsEachNewFailureOnce` | 3/3 | no | **purge** |
| `processor/rule/deadline_integration_test.go:153` | `TestDeadlineArmFailure` | 0/0 | no | leave: empty |
| `processor/rule/delivery_integration_test.go:633` | `TestSettlementByOutcome/save` | 0/0 | no | leave: empty |
| `processor/rule/entity_path_integration_test.go:782` | `TestEntityFailuresCounted/save` | 0/0 | no | leave: empty |
| `processor/rule/entity_path_integration_test.go:795` | `TestEntityFailuresCounted/a_deleted_entity's_records_cannot_be_deleted` | 1/1 | no | **purge** |
| `processor/rule/evaluate_integration_test.go:269` | `TestEvaluatorSaveFailure`, first subtest | 0/0 | yes | leave: empty |
| same line | `TestEvaluatorSaveFailure`, capped subtest | 1/4 | yes | leave: probe passed (the test puts the same record back); reset purges |
| `processor/rule/evaluate_integration_test.go:319` | `TestEvaluatorSaveFailure/a_read_that_fails_runs_nothing` | 0/0 | no | leave: empty |
| `storage/objectstore/store_integration_test.go:517` | `TestStoreHistoryMatchesModel` | data | no | **unique names**: a package-lifetime counter replaces the test-local one |
| `storage/objectstore/write_integration_test.go:448` | `TestStoredEmitFailureNaksThenRedeliveryStores` | 0/0 | yes | leave: empty |

`processor/graph-ingest/applied_sequence_integration_test.go:139` is #953's test, which runs on its own server.

`TestLocalSearchAfterWatchLoss` passed with the plant, but only because the view reopens `communityRecheck` (5 s)
after its loss and the test usually writes the key again first. Nothing orders that write before the view's reopen, so
it is purged too. The purged sites without a demonstrated failure carry data a later test that creates the same name
would read. Each is purged rather than shown to fail against every later test in its package.

## Probe output

Same test: `TestWatchLossClosesAndRecovers`, without and with the purge (`git show origin/main` copy and the changed
file, each with the plant):

```text
== main websocket
--- FAIL: TestWatchLossClosesAndRecovers (25.23s)
    state_integration_test.go:441: planted /tmp/nats/jetstream/$G/streams/.KV_ENTITY_STATES in 3bf9af498812
    state_integration_test.go:465: snapshot after recovery [{Type:put Bucket:ENTITY_STATES
      Key:acme.ops.test.system.widget.001 Revision:1 ...} {Type:put Bucket:ENTITY_STATES
      Key:acme.ops.test.system.widget.002 Revision:2 ...}], synced 2; want only the put of
      acme.ops.test.system.widget.002 and synced at 2
FAIL    github.com/c360studio/semengine/output/websocket    25.656s
== fixed websocket
ok      github.com/c360studio/semengine/output/websocket    25.652s
```

Cross test: `TestWatchLossStopsSnapshotDelivery` deletes 80 entities over the plant, then
`TestNotReadyRefusesUpgrade` creates `ENTITY_STATES` after the ordinary reset and expects one entity
(`-count=2 -run 'TestNotReadyRefusesUpgrade$|TestWatchLossStopsSnapshotDelivery$'`):

```text
== main
--- PASS: TestNotReadyRefusesUpgrade (5.19s)
    state_integration_test.go:546: planted /tmp/nats/jetstream/$G/streams/.KV_ENTITY_STATES in c73a31221fa9
--- PASS: TestWatchLossStopsSnapshotDelivery (20.20s)
    state_integration_test.go:387: snapshot [{Type:put Bucket:ENTITY_STATES
      Key:acme.ops.test.system.widget.000 Revision:1 ...
--- FAIL: TestNotReadyRefusesUpgrade (5.32s)
--- PASS: TestWatchLossStopsSnapshotDelivery (20.19s)
FAIL    github.com/c360studio/semengine/output/websocket    51.352s
== fixed
--- PASS: TestNotReadyRefusesUpgrade (5.20s)
--- PASS: TestWatchLossStopsSnapshotDelivery (20.22s)
--- PASS: TestNotReadyRefusesUpgrade (5.06s)
--- PASS: TestWatchLossStopsSnapshotDelivery (20.21s)
ok      github.com/c360studio/semengine/output/websocket    51.109s
```

graph-index, the four `deleteBucket` callers, same test:

```text
== main graph-index
--- PASS: TestRestartRebuildsRecreatedIndexBucket (0.43s)
    record_rebuild_integration_test.go:175: incoming after the reset =
      [test.link.to<acme.ops.test.system.widget.002]; want [test.link.to<acme.ops.test.system.widget.001
      test.link.to<acme.ops.test.system.widget.002]
    record_rebuild_integration_test.go:177: clean record of acme.ops.test.system.widget.001 disagrees with its
      rows: [named row not stored INCOMING_INDEX/...
--- FAIL: TestDeletingRecordsRebuildsEveryEntity (0.23s)
    record_rules_integration_test.go:291: start without records: 0 owner listings, want 12, each entity once
--- FAIL: TestRestartWithoutRecordsListsOnce (0.28s)
--- PASS: TestRecordBucketDeletedWhileRunningWithholds (1.86s)
FAIL    github.com/c360studio/semengine/processor/graph-index    3.328s
== fixed graph-index
--- PASS: TestRestartRebuildsRecreatedIndexBucket (0.44s)
--- PASS: TestDeletingRecordsRebuildsEveryEntity (0.24s)
--- PASS: TestRestartWithoutRecordsListsOnce (0.27s)
--- PASS: TestRecordBucketDeletedWhileRunningWithholds (2.01s)
ok      github.com/c360studio/semengine/processor/graph-index    3.412s
```

Sites left as they are that create the name again while it holds data, each with the plant and no change, same test
(`TestHealthNamesLostCacheWatch` was left at this point; it is purged now, see the cross-test run below):

```text
--- PASS: TestHealthNamesLostCacheWatch (40.56s)
--- PASS: TestHealthNamesLostWorkerWatch (20.13s)
--- PASS: TestEvaluatorSaveFailure (1.99s)
```

Each run logged its `planted` line before the delete. A name created again before the test ends exists when the next
reset runs, so the reset purges it; that is why these need no cross-test probe.

Cross test: `TestRunReportsLostWatch` deletes `GRAPHVIEW_IT` holding `alpha` over the plant, then
`TestRunStoppedWhileItsWatchOpens` creates it after the ordinary reset; a copy logs what the new bucket holds. The later
test passes either way, because it reads no entry, but on `origin/main` its new bucket holds the deleted entry:

```text
== graphview main
--- PASS: TestRunReportsLostWatch (20.24s)
    open_stop_integration_test.go:51: PROBE955 new GRAPHVIEW_IT: msgs=1 first=1 last=1
--- PASS: TestRunStoppedWhileItsWatchOpens (0.12s)
== graphview fixed
--- PASS: TestRunReportsLostWatch (20.23s)
    open_stop_integration_test.go:51: PROBE955 new GRAPHVIEW_IT: msgs=0 first=2 last=1
--- PASS: TestRunStoppedWhileItsWatchOpens (0.30s)
```

Cross test: `TestHealthNamesLostCacheWatch/before_the_first_build` deletes `EMBEDDING_INDEX` holding the pending
record of `held` over the plant and never creates it again; `TestConfiguredTextSuffixesSelectText` then starts a
one-worker component after the ordinary reset and expects the worker to open `hold` first. A copy logs the bucket at its
start (`-count=2 -run 'TestConfiguredTextSuffixesSelectText$|TestHealthNamesLostCacheWatch$/^before'`):

```text
== main
    hop1_integration_test.go:297: PROBE955 EMBEDDING_INDEX at start: msgs=0 first=0 last=0
--- PASS: TestConfiguredTextSuffixesSelectText (0.21s)
    withhold_integration_test.go:288: planted /tmp/nats/jetstream/$G/streams/.KV_EMBEDDING_INDEX in 345ce3c941d2
    --- PASS: TestHealthNamesLostCacheWatch/before_the_first_build (20.11s)
    hop1_integration_test.go:297: PROBE955 EMBEDDING_INDEX at start: msgs=1 first=1 last=1
    hop1_integration_test.go:301: the Worker opened "held"; want hold
--- FAIL: TestConfiguredTextSuffixesSelectText (0.15s)
FAIL    github.com/c360studio/semengine/processor/graph-embedding    41.084s
== fixed
    hop1_integration_test.go:297: PROBE955 EMBEDDING_INDEX at start: msgs=0 first=0 last=0
--- PASS: TestConfiguredTextSuffixesSelectText (0.21s)
    withhold_integration_test.go:299: planted /tmp/nats/jetstream/$G/streams/.KV_EMBEDDING_INDEX in 2501603849cf
    --- PASS: TestHealthNamesLostCacheWatch/before_the_first_build (20.14s)
    hop1_integration_test.go:297: PROBE955 EMBEDDING_INDEX at start: msgs=0 first=2 last=1
--- PASS: TestConfiguredTextSuffixesSelectText (0.07s)
ok      github.com/c360studio/semengine/processor/graph-embedding    41.028s
```

Repeated runs: `TestStoreHistoryMatchesModel` under `-count=2`, a copy logging each bucket name. The two runs create 100
buckets, `HISTORY_1` to `HISTORY_100`, none twice; each still reports its own count:

```text
    store_integration_test.go:582: history runs completed: 50; assertions run: map[...]
--- PASS: TestStoreHistoryMatchesModel (0.54s)
    store_integration_test.go:582: history runs completed: 50; assertions run: map[...]
--- PASS: TestStoreHistoryMatchesModel (0.38s)
ok      github.com/c360studio/semengine/storage/objectstore    1.360s
```
