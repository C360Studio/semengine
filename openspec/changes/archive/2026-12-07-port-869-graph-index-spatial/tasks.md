# Tasks: port-869-graph-index-spatial

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail (a new symbol's test fails
to build) before the code it covers. Premises are at base `211a3d58`; pin cites at `8b99efe9`.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Done: `Judged-by: codex (gpt-6-astra, high) sha256:c7898b607d02`, committed at d644e4a7 (ruling
  <https://github.com/C360Studio/semengine/pull/901#issuecomment-7494164680>).
- [x] 1.2 A Fable session reads the design before implementation (owner ruling on #740: new exported surface in
  `graph` and `graph/readiness`); its findings are written into `design.md` before 1.1's digest. Check: `design.md`
  § Context names the read. Done: PR #901 comment 7493609157, folded in at fa82853a.

## 2. Shared surface

- [x] 2.1 `graph`: the `polygon` row (`graph.spatial.query.polygon`, responder `graph-index-spatial`, enveloped,
      `SpatialData`), `SpatialPolygonRequest` (`polygon` raw JSON, `limit`, `MinRevisionField`),
      `SpatialData.UnusableLocations` (`unusable_locations`, not `omitempty`); doc comments stop calling the responder
      absent. `TestQueryVerbsDeclareEachRespondersVerbs` updated first. The ledger `graph` contract names them.
      Premises: `graph/query_verbs.go:36-38,106-107`, `graph/query_search_types.go:7-8,79-83,108-121`. Check: `task
      verify`.
- [x] 2.2 `graph/readiness.KeyGraphIndexSpatial` = `"graph-index-spatial"`; remove `graph.BucketSpatialIndex`
  (`graph/constants.go:24`), its catalog row (`graph/kvcatalog/kvcatalog.go:181`) and test row
  (`kvcatalog_test.go:191`). Check: `git grep -n 'BucketSpatialIndex\|"SPATIAL_INDEX"' -- '*.go'` finds only
  `natsclient/kv_retention_test.go`; `task verify`.

## 3. The component (`processor/graph-index-spatial`)

- [x] 3.1 Config and factory (D5): `component.DecodeConfig`; keys `ports`, `startup_attempts`, `startup_interval_ms`;
      default inputs `follower.InputPort()` and the required `nats-request` input `spatial_queries` on
      `graph.spatial.query.*` (`graph.spatial` v1, shaped as `processor/graph-query/config.go:43-54`); `Validate`
      calls `follower.CheckInputs` with an admit function accepting that port alone, refuses a configuration without
      it or with it changed, `ports.outputs` and negative waits; `DeclarePorts` returns the inputs and no output.
      Tests first: `TestConfigRefusesUnknownKey` (`workers`, `batch_size`, `geohash_precision`, each named),
      `TestConfigRefusesKeyInAnotherCase`, `TestConfigRefusesOutputs`, `TestConfigRefusesNegativeStartupWait`,
      `TestDeclarePortsNoOutputs`, `TestConfigRequiresQueriesPort` (missing, altered; default holds it), and in
      `composition` `TestTwoSpatialInstancesRefused` (two instances give a `request_subject_conflict` error, one gives
      none; #885's fix shape, `composition/analyze.go:245-310`). Premises: `processor/graph-lexical/config.go:42-105`.
      Check: `task verify`.
- [x] 3.2 The index (D1, D2): located, unusable and not-located entities by the spec's rule, reading the
      `vocabulary.GeoLocation*` constants; a delivery at or below the held revision ignored; a move replaces, a delete
      or damaged value removes. Tests first: `TestLocationRules` (table, every unusable cause),
      `TestOlderDeliveryIgnored`, `TestMovedEntityLeavesOldPosition` (P2), `TestDeleteRemovesEntity` (P3, an older
      write after the delete ignored), and `TestBoundsMatchesOracle` (rapid, generated boxes and points including
      crossing boxes, spans of 360 or more, `east` - `west` below -360 (refused) and longitudes west of `west` (a mod
      taken in [0, 360)), against an oracle that walks east from `west` in whole-degree steps plus the exact endpoint;
      seed and completed checks recorded). A note in `notes/3.2.md` records, at 100,000 located among 1,000,000 keys:
      heap, time to ready from start, one bounds query's time, one polygon query's time at 1,000 positions over
      100,000 entities in its box, and how long a delivery waits while that query runs (D1's and D4's `// shortcut:`
      triggers). Premises: `vocabulary/predicates.go:31-36`, `graph/follower/follower.go:62-79`. Check: `task verify`.
- [x] 3.3 Lifecycle (D5): `component.Lifecycle`; `follower.Open` with `Key: readiness.KeyGraphIndexSpatial`, `Failed`
      returning (0, nil); one run context ended in cleanup; `follower.ServeQueries(...,
      graph.ResponderGraphIndexSpatial, ...)` last, subscriptions stored before the error check; `Health` over
      `Stuck`; gauges `located` and `unusable_locations` on the injected registry (`TestIndexGauges`). Premises:
      `processor/graph-lexical/component.go:175-288`. Check: `task verify`.
- [x] 3.4 Handlers (D3, D4): `graph.DecodeQueryRequest`, the request checks, then `QueryPosition(ctx, req.MinRevision,
      nil)`, then the read, then `Position.Reply`. Tests first: `TestBoundsRequestRefusals` (each rule, `east` -
      `west` below -360 among them), `TestPolygonRequestRefusals` (other kind named, `coordinates` `[]`, short ring,
      open ring, 1,001 positions refused and 1,000 answered), `TestQueryRefusedPastItsDeadline` (after the build, a
      context already ended: transient `internal` from the scan, not `index_not_ready` from `QueryReady`,
      `graph/follower/follower.go:487-500`; no results), `TestChecksBeforePosition` (each verb, a malformed request on
      a follower not yet ready is `invalid_request`), `TestReplyOrderLimitTruncated` (smallest IDs ascending;
      `truncated` exactly when more matched; P5), `TestBoundsAcrossAntimeridian` (P6, both spellings). The review
      record confirms each handler's `QueryPosition` precedes its first index read. Premises:
      `graph/follower/query.go:32-63`, `processor/graph-lexical/query.go:26-76`. Check: `task verify`.
- [x] 3.5 Integration (`integration` tag, shared server): `TestQueryWithheldUntilBuilt`, `TestMinRevisionBoundary`,
      `TestReplyProducerIsResponder` (producer equals `graph.ResponderGraphIndexSpatial` and the `GRAPH_STATUS` key
      the component publishes), `TestDamagedEntityLeftOutAndCounted`, `TestUnusableLocationsCounted`,
      `TestRestartRebuildsSameAnswers`, `TestPolygonQuery`. Check: `task verify`.
- [x] 3.6 The shared lifecycle floor (`internal/harness/lifecycletest`) passes for the component. Premises:
      `processor/graph-lexical/lifecycle_integration_test.go`. Check: `task verify`.
- [x] 3.7 graph-query reaches it: the smoke stack (`internal/smoke/stack_integration_test.go:129-137`) registers the
      component and sets `spatial_enabled`; a located entity is answered through `graph.query.spatial`. Check: `task
      verify`.

## 4. Ledger and docs

- [x] 4.1 Ledger row `processor/graph-index-spatial` (`adapt`, `source_sha` the pin, contract from the spec,
  consumer purpose naming semconnect and graph-query); package `README.md` carrying the pin concept guide's location
  contract (`docs/concepts/30-spatial-temporal-queries.md:32-58`, bare predicates dropped) and the limits D4 declares.
  Check: `task verify`.
- [x] 4.2 `docs/repository-map.md:13,74,92`, `graph/README.md:65-67`, `processor/graph-query/doc.go:37`,
      `processor/graph-query/README.md:19,43`, `docs/admission-ledger.yaml:4543`,
      `.agents/skills/query-pattern/SKILL.md:37-38` stop calling the responder absent;
      `processor/graph-query/revision_integration_test.go:198-217` says why the four forwards are stubbed (not that
      their responders are absent) and its bounds stub reply carries `"unusable_locations"`; ADR-108's Status gains an
      amendment note for D1. Check: `git grep -n -i 'not in the tree\|not yet in the tree'` names no spatial
      responder; `task docs:check`; `task verify`.

## 5. Issues, review, archive

- [x] 5.1 Comments on #141, #109, #196, #195, #892 and #870 as design § Issues says; URLs recorded here.
  Done: [#141](https://github.com/C360Studio/semengine/issues/141#issuecomment-7495527163),
  [#109](https://github.com/C360Studio/semengine/issues/109#issuecomment-7495527834),
  [#196](https://github.com/C360Studio/semengine/issues/196#issuecomment-7495528533),
  [#195](https://github.com/C360Studio/semengine/issues/195#issuecomment-7495529290),
  [#892](https://github.com/C360Studio/semengine/issues/892#issuecomment-7495530021),
  [#870](https://github.com/C360Studio/semengine/issues/870#issuecomment-7495530629).
- [x] 5.2 Another agent's review approves the head; its record is on the PR and confirms 3.4's position check.
  Check: the record's URL. Done: codex (gpt-6-astra, high), `Verdict: APPROVE` at `d483d7b2`
  (<https://github.com/C360Studio/semengine/pull/901#issuecomment-7498373025>), after REQUEST CHANGES at `03960751`
  and `7e3c587a`; round 1's record confirms the order request checks, `QueryPosition`, first index read,
  `Position.Reply` on both verbs, and round 2's confirms it still holds.
- [x] 5.3 Sync the spec deltas to `openspec/specs/` checked against the code, and archive as the last content commit.
  Check: `task spec:check`.

## 6. Review round 1 (record at `03960751`, PR comment 7496494791)

- [x] 6.1 HIGH `index.go:223`: a context that ends during the scan's last stride or the sort is refused, never
  answered; the 5 s bound counts from when the handler is called; the spec and README state what the bound covers.
  Check: `TestSearchRefusedWhenContextEndsDuringScan` failed first (`search answered 1 hits, err <nil>`), passed
  after; `task mutate:check` dropping the check after the sort: detection. Both superseded by 7.1.
- [x] 6.2 HIGH `query.go:222`: the bounding-box test never changes the polygon answer (the box is widened past
  geojson's boundary tolerance). Check: `TestPolygonPrefilterKeepsContainment` (witnesses, then generated) failed
  first (`lon -1e-13 … matched false; Contains after Normalize says true`), passes after, 20,000 checks at
  `-rapid.seed=901`; `task mutate:check` with the margin at 0 and at 5e-13: detection both.

## 7. Review round 2 (record at `7e3c587a`, PR comment 7497485552)

- [x] 7.1 HIGH `query.go:127`, finding 1's last path: a context ending while the reply is built was still answered.
  `answer` now checks its context after building the reply, its last step, on both verbs; the search's post-sort check
  moved there (the search keeps its early checks), so the one guarantee sits after all the work and a test can reach
  it. The spec, README, ledger contract, `cleanup`'s comment and notes 3.2 and 3.4 say where the context is checked
  and what may run past the bound. Check: `TestAnswerRefusedWhenContextEndsBeforeItReturns` (both verbs; the cancel
  comes from the match function, after the scan's last early check) failed with the post-sort check moved out and no
  final check (`reply {"data":{"results":[…]}…} err <nil>`), passes with it; the same test with the final check
  removed (an overlay outside the tree, source SHA-256 equal before and after): fails, so detection.
