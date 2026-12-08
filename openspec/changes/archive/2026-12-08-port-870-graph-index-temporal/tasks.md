# Tasks: port-870-graph-index-temporal

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail (a new symbol's test fails
to build) before the code it covers. Premises are at base `3540c525`; pin cites at `8b99efe9`.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
- [x] 1.2 A Fable session reads the design before implementation (owner ruling on #740: new exported surface in
  `component`, `graph`, `graph/readiness` and `vocabulary`, and a field type change consumers compile against); its
  findings are written into `design.md` before 1.1's digest. Check: `design.md` § Context names the read.

## 2. The status vocabulary (D6, D7; closes #110)

- [x] 2.1 `component.HealthState` with `HealthRunning`, `HealthDegraded`, `HealthStopped`; `HealthStatus.Status` takes
      the type; `Lifecycle.Health` writes only the constants. Tests first: `TestHealthStatesOnTheWire` (each constant
      marshals as `"status":"running"`, `"degraded"`, `"stopped"`, and decodes back), and
      `TestLifecycleReadsInEveryPhase` compares the constants. `component/discovery_status_test.go:16-36` and
      `:244-255`, which call `healthy`, `degraded`, `unhealthy` the valid values and assert a `string` field, are
      rewritten to the three words or removed; its `:74` and `:166` assign or compare a `string` variable and stop
      compiling. These compile but fail, since testify compares a `string` with a `HealthState` as unequal, and take the
      constant: `processor/graph-ingest/poison_scoping_test.go:86`, `:729`; `processor/rule/deadline_sweep_test.go:399`;
      `processor/rule/processor_lifecycle_test.go:124`; `service/component_manager_lifecycle_test.go:636-637`.
      Premises: `component/discovery.go:64-72`, `component/lifecycle_type.go:95-123`, the model
      `graph/index_status.go:139-160`. Check: `task verify`.
- [x] 2.2 The two readers compare the constant: `processor/graph-ingest/readiness.go:119`,
      `storage/objectstore/input_check.go:107`. `health.FromComponentHealth` is unchanged (D7, recommended): its
      scenario "A component that reports itself degraded" (`openspec/specs/health-status/spec.md:54-57`) still holds.
      Check: `git grep -n 'Status != "stopped"' -- '*.go' ':!*_test.go'` is empty; `task verify`.
- [x] 2.3 `component/README.md` § New component and the `component` ledger row name the type and its three words;
      the `component-lifecycle` delta is synced at archive. Check: `task docs:check`.

## 3. Shared surface

- [x] 3.1 `graph`: `TemporalHit.Time` (`time`), `TemporalData.UnusableTimes` (`unusable_times`, not `omitempty`);
      doc comments stop calling the responder absent and say what each field means (D3); `Time`'s shows the order
      and promises no paging. `TemporalRangeRequest`'s comment (`graph/query_search_types.go:106-109`, "the entities
      that changed") becomes: the entities whose indexed time lies in the range (D2). The ledger `graph` contract
      names them. Premises: `graph/query_search_types.go:7-15,94-115`, `graph/query_verbs.go:40-42`. Check:
      `task verify`.
- [x] 3.2 `graph/readiness.KeyGraphIndexTemporal` = `"graph-index-temporal"`; `vocabulary.TimeObservationRecorded` =
      `"time.observation.recorded"`; remove `graph.BucketTemporalIndex`, `BucketTemporalIndexReverse`
      (`graph/constants.go:24-29`), their catalog rows (`graph/kvcatalog/kvcatalog.go:180-183`) and test rows
      (`kvcatalog_test.go:191-192`). Check: `git grep -n 'BucketTemporalIndex\|TEMPORAL_INDEX' -- '*.go' ':!*_test.go'`
      is empty; `task verify`.

## 4. The component (`processor/graph-index-temporal`)

- [x] 4.1 Config and factory (D5): as `processor/graph-index-spatial/config.go:13-121`, with the queries port
      `temporal_queries` on `graph.temporal.query.*` (`graph.temporal` v1). Tests first: `TestConfigRefusesUnknownKey`
      (`time_resolution`, `workers`, `batch_size`, each named), `TestConfigRefusesKeyInAnotherCase`,
      `TestConfigRefusesOutputs`, `TestConfigRefusesNegativeStartupWait`, `TestDeclarePortsNoOutputs`,
      `TestConfigRequiresQueriesPort`, `TestKeyIsResponder`, and in `composition` `TestTwoTemporalInstancesRefused`
      (`composition/analyze.go:245-310`). Check: `task verify`.
- [x] 4.2 The index and the time rule (D1, D2): indexed, unusable and timeless entities by the spec's rule, reading
      `vocabulary.TimeObservationRecorded`; a delivery at or below the held revision ignored; a move replaces, a delete
      or damaged value removes. Tests first: `TestTimeRules` (table: RFC 3339 with offset and fraction, Unix seconds
      with fraction, NaN, infinities, 1e19, a five-digit year, `true`, `null`, a date-only string, two usable values
      (the later wins), one usable and one not (the usable wins), no predicate with `UpdatedAt` and with none (counted
      unusable)); the year rule is applied to a number before it is converted, since an out-of-range float-to-integer
      conversion is implementation-dependent in Go; `FuzzObservationTime` (never panics; whether a number is accepted is
      decided from its range, apart from the code's result; an accepted value, in UTC as the reply writes it, lies in
      years 0 to 9999 and marshals as a `graph.TemporalHit`; an accepted string round-trips),
      `TestOlderDeliveryIgnored`, `TestMovedEntityLeavesOldTime`, `TestDeleteRemovesEntity`, and
      `TestRangeMatchesOracle` (rapid; times drawn at and one nanosecond either side of each bound and of each hour
      edge, against `start <= t <= end` over a plain list; seed and completed checks recorded). `notes/4.2.md` records,
      at 1,000,000 keys all with a write time: heap, time to ready from start, one full-range query's time, and a
      delivery's wait while such queries run back to back (D1's and D4's `// shortcut:` triggers). Premises:
      `processor/graph-index-spatial/index.go:93-238`, `graph/follower/follower.go:62-79`. Check: `task verify`.
- [x] 4.3 Lifecycle (D5; closes #109): `component.Lifecycle`; `follower.Open` with `Key: key` and an unresolved write
      count of 0 (`Config.Failed`); one run context ended in cleanup; `follower.ServeQueries(...,
      graph.ResponderGraphIndexTemporal, ...)` last, subscriptions stored before the error check; `Health` over `Stuck`;
      gauges `indexed{source}`, `unusable_times` and `ignored_observations` (`TestIndexGauges`). Premises:
      `processor/graph-index-spatial/component.go:133-263`. Check: `task verify`.
- [x] 4.4 Handler (D3, D4): `graph.DecodeQueryRequest`, the checks, `QueryPosition(ctx, req.MinRevision, nil)`, the read
      (stopping early when it sees the context has ended), `Position.Reply`, then the final context check; the paging
      limit marked `// shortcut:` (trigger: the first caller that pages, D3). Tests first: `TestRangeRequestRefusals`
      (each rule: absent and `null` times, start after end, limit -1 and 1,001, unknown key), `FuzzRangeRequest` (never
      panics; an accepted request has both times set, start not after end and a limit in range),
      `TestChecksBeforePosition`, `TestReplyOrderLimitTruncated` (earliest first, ties by ID, each with its time;
      `truncated` exactly when more matched), `TestQueryRefusedPastItsDeadline`,
      `TestAnswerRefusedWhenContextEndsBeforeItReturns` (the cancel arrives after the read's last early check; refused,
      no reply). The review record confirms `QueryPosition` precedes the first index read. Premises:
      `graph/follower/query.go:32-63`, `processor/graph-index-spatial/query.go:56-140`. Check: `task verify`.
- [x] 4.5 Integration (`integration` tag, shared server): `TestQueryWithheldUntilBuilt`, `TestMinRevisionBoundary`,
      `TestReplyProducerIsResponder` (producer equals `graph.ResponderGraphIndexTemporal` and the published
      `GRAPH_STATUS` key), `TestDamagedEntityLeftOutAndCounted`, `TestUnusableTimesCounted`,
      `TestRestartRebuildsSameAnswers`. Check: `task verify`.
- [x] 4.6 The shared lifecycle floor (`internal/harness/lifecycletest`) passes for the component. Premises:
      `processor/graph-index-spatial/lifecycle_integration_test.go`. Check: `task verify`.
- [x] 4.7 graph-query reaches it: the smoke stack (`internal/smoke/stack_integration_test.go:94-95`, `:125-138`)
      registers the component and sets `temporal_enabled`; an entity written is answered through
      `graph.query.temporal`. Check: `task verify`. Prerequisite (judge ruling, PR #902 comment 7520107284): the
      smoke run showed an entity created on graph-ingest's stream lane is stored with a zero write time, so the
      design's write-time path (D1, D2) fails for it; that fix is #904, in its own graph-ingest pull request that
      merges first, and this PR does not close it. After it merges, merge `origin/main` here and finish this task
      with `unusable_times` 0 asserted. #904 merged (728f70a7) and was merged here; the smoke stack passes with
      `unusable_times` 0, and failed with 11 of 12 before it (PR #902 comment 7520007954).

- [x] 4.8 Review round 1 (PR #902 comment 7526119688): `TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop`
      proves the failed-cleanup branch (lifecycle-suite "Each ported component proves its failed-cleanup branch")
      and is named in the ledger row; the smoke stack answers an entity with no observation at its stored write
      time; the ledger's known risk no longer calls the zero write time current. Check: the three cleanup mutants
      and a shifted write-time fallback each fail their test (PR comment); `task verify`.

## 5. Ledger and docs

- [x] 5.1 Ledger row `processor/graph-index-temporal` (`adapt`, `source_sha` the pin, contract from the spec, consumer
      purpose naming graph-query and semconnect's composition); `graph/readiness`, `vocabulary` and `graph/kvcatalog`
      rows updated; package `README.md` carrying the time rule (pin `README.md:103-117`, without the buckets) and D4's
      limits. Check: `task verify`.
- [x] 5.2 `docs/repository-map.md:13`, `:91`, `graph/README.md:67`, `processor/graph-query/doc.go:37-38`,
      `processor/graph-query/README.md:20`, `processor/graph-query/MIGRATION.md:152,214`,
      `docs/admission-ledger.yaml:4551`, `.agents/skills/query-pattern/SKILL.md:38` stop calling the responder absent
      and name the reply's fields; `processor/graph-query/revision_integration_test.go:220`'s stub carries `time` and
      `unusable_times`; ADR-108's Status gains an amendment note for D1. Check: `git grep -n -i 'temporal responder is
      not\|neither is in SemEngine yet\|temporal. has no responder' -- ':!openspec/'` is empty; `task docs:check`;
      `task verify`.

## 6. Issues, review, archive

- [x] 6.1 Comments on #141, #892, #196, #195 and #888 as design § Issues says; URLs recorded here:
  <https://github.com/C360Studio/semengine/issues/141#issuecomment-7528278675>,
  <https://github.com/C360Studio/semengine/issues/892#issuecomment-7528279394>,
  <https://github.com/C360Studio/semengine/issues/196#issuecomment-7528280090>,
  <https://github.com/C360Studio/semengine/issues/195#issuecomment-7528280934>,
  <https://github.com/C360Studio/semengine/issues/888#issuecomment-7528281963>.
- [x] 6.2 Another agent's review approves the head; its record is on the PR and confirms 4.4's order. Check: the
  record's URL: <https://github.com/C360Studio/semengine/pull/902#issuecomment-7528183521> (APPROVE at e3ec58a1; 4.4's
  order confirmed in round 1, <https://github.com/C360Studio/semengine/pull/902#issuecomment-7526119688>).
- [x] 6.3 Sync the spec deltas to `openspec/specs/` checked against the code, and archive as the last content commit.
  Check: `task spec:check`.
