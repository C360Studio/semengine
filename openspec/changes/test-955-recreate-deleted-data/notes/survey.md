# Notes: the survey for #955

## What makes a site exposed

The server deletes a stream by renaming its directory to a dot-prefixed name and removing that in the background.
While an earlier deletion of the same name is still being removed, the rename fails, the server ignores the failure,
and the files stay where the next stream of that name finds them (`nats-server` `filestore.go` `fileStore.Delete`,
`stream.go` "Ignore errors."; read for #953 at 2.15.0 and 2.15.3). The shared server's reset purges and deletes every
stream before each test, so a test's own delete of a name an earlier test also used can collide with the reset's.

A site is exposed only when all three hold:

1. the test deletes a name the reset may just have deleted (any name another test in the package creates);
2. the name holds data the test wrote before the delete (the reset already purged what earlier tests wrote);
3. something creates the name again later in the same test, and the test reads what the new one holds.

Without (3) the leftover files are purged by the next test's reset, which the reset's own purge handles. Without (2)
the recovered stream holds nothing, only its old sequence numbers.

## How a site was checked

Each site was read on `origin/main` at `9525bf3d`. For each one that deletes and then recreates a name holding data,
a `go test -overlay` copy (local only, removed) plants a non-empty dot-prefixed directory for that stream in the
package's shared container just before the delete, which puts the server in the failed-rename state at once (the
fixture's own test, `TestSharedServerAndReset`, "deleted stream files still being removed", does the same). The
container is found by the port the test's connection uses. A site whose test fails with the plant is exposed.

## Sites

`Delete` is the line on `origin/main`. "Recreated" says whether anything creates the name again in the test.
"Planted" is the probe's result with the plant and no fix.

| Delete | Test | Recreated | Data at delete | Planted | Disposition |
| --- | --- | --- | --- | --- | --- |
| `graph/embedding/storage_integration_test.go:158` | history buckets | no | n/a | not run | leave: one name per history, never reused |
| `graph/embedding/vector_cache_integration_test.go:175` | `TestVectorCacheRunReportsLostWatch` | no | n/a | not run | leave |
| `graph/embedding/worker_integration_test.go:120` | lost watch | no | n/a | not run | leave |
| `graph/follower/follower_integration_test.go:793` | `TestFollowerDeclaresLostFeed` | yes, in one case | one entity | pass | leave: reads only Stuck, the envelope and QueryReady |
| `graph/kvcatalog/storage_report_integration_test.go:196` | storage report | no | n/a | not run | leave |
| `natsclient/client_integration_test.go:72` | bucket operations | no | n/a | not run | leave |
| `output/websocket/state_integration_test.go:441` | `TestWatchLossClosesAndRecovers` | yes | one entity | **fail** | **purge before the delete** |
| `output/websocket/state_integration_test.go:546` | loss during delivery | no | n/a | not run | leave |
| `processor/graph-clustering/component_integration_test.go:358` | `TestStopLeavesNothing` | yes | none | not run | leave: the bucket was created empty and nothing wrote it |
| `processor/graph-clustering/publication_integration_test.go:234` | `TestLostFeedStopsPublication` | no | n/a | not run | leave |
| `processor/graph-clustering/publication_integration_test.go:412` | `TestPersistentPublicationFailureIsStuck` | yes | none written by the test | pass | leave |
| `processor/graph-clustering/publication_integration_test.go:488` | `TestStopWaitsForTick` | no | n/a | not run | leave |
| `processor/graph-embedding/embedder_integration_test.go:29` | `dropEntityStates` callers | no | n/a | not run | leave |
| `processor/graph-embedding/hop1_integration_test.go:520` | lifecycle suite | yes | none | not run | leave: created empty, nothing wrote it |
| `processor/graph-embedding/withhold_integration_test.go:242` | `TestHealthNamesLostCacheWatch` | yes | embedding records | pass | leave: reads only Health and refusals |
| `processor/graph-embedding/worker_integration_test.go:205` | `TestHealthNamesLostWorkerWatch` | yes | embedding records | pass | leave: reads only Health and its own new record |
| `processor/graph-index-spatial/lifecycle_integration_test.go:81` | lifecycle suite | yes | none | not run | leave: created empty, nothing wrote it |
| `processor/graph-index-temporal/lifecycle_integration_test.go:82` | lifecycle suite | yes | none | not run | leave: created empty, nothing wrote it |
| `processor/graph-index/index_integration_test.go:464` | failed write, repair | yes | none | not run | leave: graph-index had indexed nothing yet |
| `processor/graph-index/index_integration_test.go:524` | failed write after the latch | yes | none | not run | leave: graph-index had indexed nothing yet |
| `processor/graph-index/index_integration_test.go:578` | `TestErrorCountCountsOutcomesNotOperations` | no | n/a | not run | leave |
| `processor/graph-index/lifecycle_integration_test.go:105` | lifecycle suite | yes | none | not run | leave: created empty, nothing wrote it |
| `processor/graph-index/lifecycle_integration_test.go:500` | failed write and repair | yes | none | not run | leave: graph-index had indexed nothing yet |
| `processor/graph-index/query_integration_test.go:257` | refusal before reads | no | n/a | not run | leave |
| `processor/graph-index/query_integration_test.go:282` | not ready first | no | n/a | not run | leave |
| `processor/graph-index/query_integration_test.go:827` | `TestQueriesAreRefusedWhileTheFeedIsLost` | no | n/a | not run | leave |
| `processor/graph-index/record_rules_integration_test.go:166` | `deleteBucket`, four callers below | yes | yes | see below | **purge in the helper** |
| ↳ `record_rebuild_integration_test.go:94` | `TestRestartRebuildsRecreatedIndexBucket` | yes | index rows | pass | covered by the helper |
| ↳ `record_rebuild_integration_test.go:172` | `TestDeletingRecordsRebuildsEveryEntity` | yes | records | **fail** | covered by the helper |
| ↳ `record_rules_integration_test.go:284` | `TestRestartWithoutRecordsListsOnce` | yes | records | **fail** | covered by the helper |
| ↳ `record_rules_integration_test.go:446` | `TestRecordBucketDeletedWhileRunningWithholds` | yes | records | pass | covered by the helper |
| `processor/graph-ingest/health_integration_test.go:118` | `TestIntegration_LoopEndedByStreamRecreatedStaysUnhealthy` | yes | stream messages | pass | leave: reads only Health and the envelope |
| `processor/graph-lexical/bodies_integration_test.go:89` | `TestUnreadBodyCountedThenRepairedOnObjectStore` | yes | none | pass | leave |
| `processor/graph-lexical/lifecycle_integration_test.go:83` | lifecycle suite | yes | none | not run | leave: created empty, nothing wrote it |
| `processor/graph-query/localsearch_integration_test.go:889` | `TestLocalSearchAfterWatchLoss` | yes, twice | one record | pass | leave: see below |
| `processor/graph-query/localsearch_integration_test.go:1088` | lost watch logged | no | n/a | not run | leave |
| `processor/rule/deadline_integration_test.go:153` | `TestDeadlineArmFailure` | no | n/a | not run | leave |
| `processor/rule/delivery_integration_test.go:633` | save failure | no | n/a | not run | leave |
| `processor/rule/entity_path_integration_test.go:782` | save failure | no | n/a | not run | leave |
| `processor/rule/entity_path_integration_test.go:795` | records cannot be deleted | no | n/a | not run | leave |
| `processor/rule/evaluate_integration_test.go:269` | `TestEvaluatorSaveFailure`, two subtests | yes | none, then one record | pass | leave: the capped case puts the same record back itself |
| `processor/rule/evaluate_integration_test.go:319` | read that fails | no | n/a | not run | leave |
| `storage/objectstore/store_integration_test.go:517` | `TestStoreHistoryMatchesModel` | no | n/a | not run | leave: one name per run, never reused |
| `storage/objectstore/write_integration_test.go:448` | `TestStoredEmitFailureNaksThenRedeliveryStores` | yes | none | pass | leave |

`processor/graph-ingest/applied_sequence_integration_test.go:139` is #953's test, which already runs on its own server.

`TestLocalSearchAfterWatchLoss` deletes `COMMUNITY_INDEX` twice, so it can collide with itself, but the view reopens
only `communityRecheck` (5 s) after its loss, and the test writes the one key again within milliseconds of creating
the bucket, so the view reads the new record. The planted probe passed both rounds.

## Probe output

The websocket test, without and with the purge (`git show origin/main` copy and the changed file, each with the plant):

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

graph-index, the four `deleteBucket` callers:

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

The sites left as they are, each with the plant and no change:

```text
--- PASS: TestFollowerDeclaresLostFeed (30.42s)
--- PASS: TestHealthNamesLostCacheWatch (40.56s)
--- PASS: TestHealthNamesLostWorkerWatch (20.13s)
--- PASS: TestIntegration_LoopEndedByStreamRecreatedStaysUnhealthy (0.37s)
--- PASS: TestEvaluatorSaveFailure (1.99s)
--- PASS: TestPersistentPublicationFailureIsStuck (10.26s)
--- PASS: TestUnreadBodyCountedThenRepairedOnObjectStore (35.32s)
--- PASS: TestStoredEmitFailureNaksThenRedeliveryStores (30.82s)
--- PASS: TestLocalSearchAfterWatchLoss (50.28s)
```

Each run logged its `planted` line before the delete. "not run" sites rest on the reading above: nothing creates
the name again, or the test created the name empty and nothing wrote to it before the delete.
