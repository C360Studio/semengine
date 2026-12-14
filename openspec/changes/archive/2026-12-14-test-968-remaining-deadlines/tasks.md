# Tasks: test-968-remaining-deadlines

One PR. Gates per code task: `task verify` on a clean tree. Site lines are on `main` at `ebdb7c54`.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Approved by the owner at `sha256:0059d8711f36` after two judge No rulings:
  <https://github.com/C360Studio/semengine/pull/993#issuecomment-7697532024>

## 1. The change

- [x] 1.1 These 28 take the test or benchmark context directly (`b.Context()` in the benchmark):
  `graph/embedding/vector_cache_integration_test.go:67`, `:187`, `worker_integration_test.go:132`;
  `internal/cache/benchmark_test.go:186`; `internal/harness/natsfixture/fixture_integration_test.go:55`, `:608`,
  `shared_integration_test.go:397`, `stop_integration_test.go:47`; `internal/harness/prochost/prochost_test.go:130`,
  `:173`, `:187`, `:233`, `:273`, `:299`, `:361`, `:454`, `:523`, `:529`, `:608`; `metric/lifecycle_test.go:104`;
  `pkg/buffer/buffer_test.go:645`; `pkg/graphview/integration_test.go:167`, `:314`;
  `processor/graph-index/lifecycle_integration_test.go:348`; `processor/rule/config_manager_integration_test.go:65`;
  `storage/objectstore/component_integration_test.go:208`, `:244`, `:288`. The three deferred objectstore `Stop`s,
  `component_integration_test.go:107`, `write_integration_test.go:153` and `stop_join_integration_test.go:127`
  (the defer at `:125-132`), keep their 30 s timeout and cancel, with only the parent changed to
  `context.Background()`: they are teardown, `t.Context()` is cancelled only after defers return, and the Start
  context is no parent (`write_integration_test.go:297-303` cancels it).
  Why: each awaits memory, a file, a child's exit, `NextMsgWithContext` (no deadline needed, nats.go v1.56.0
  `context.go:109-175`), a container removal with no JetStream call (`Shared.Stop`, `shared.go:185-191`), an explicit
  `Fixture.Stop`, whose only JetStream reads run under the evidence budget (`stop.go:43-52`, `evidence.go:84-88`), or a
  `Stop` that drains and joins under ctx (`natsclient/client.go:976-999`, `storage/objectstore/component.go:513-540`,
  `processor/graph-index/component.go:305-332`, `internal/dispatch/keyed_pool.go:290-316`).
- [x] 1.2 These 14 take an hour: `internal/harness/natsfixture/fixture_integration_test.go:334`, `:537`,
  `mapped_port_integration_test.go:39` (`Restart`, `restart.go:33-35`; the last keeps its `ctx` parent),
  `fixture_integration_test.go:428`,
  `shared_integration_test.go:336`, `:368` (`FlushWithContext`, `context.go:184-186`);
  `internal/smoke/smoke_integration_test.go:1146`, `:1164`, `:1224`, `:1311`, `:1355`,
  `warm_restart_integration_test.go:182` (`Start`, whose `AccountInfo` has JetStream's 5 s fallback, `deps.go:62-65`;
  `Restart`, `RestartAfter`); `pkg/lifecycle/harness_gate_integration_test.go:146`,
  `transition_phase_integration_test.go:24` (graph-ingest `Start`'s catalog and consumer setup). The smoke sites already
  pass an hour through `brokerBudget`; they spell `time.Hour`, and `brokerBudget` goes.
- [x] 1.3 These 4 two-second waits go. `output/websocket/websocket_integration_test.go:711`, `:742`: both client
  selects are removed and `requireClosedByStop` (`:421-430`), which already receives on the client's end, is called
  directly; at `:742` the explicit receive on the supervisor stays before the client assertion.
  `processor/graph-index/lifecycle_integration_test.go:414` (feeds) and
  `processor/graph-query/lifecycle_integration_test.go:338` (community view supervisor) become a plain receive with a
  comment naming what it waits for.
- [x] 1.4 These 28 are marked `// Own deadline: <reason>` on the line above. An expired or ending context is the
  behaviour under test: `graph/follower/follower_integration_test.go:1075`; `graph/query/classifier_chain_test.go:273`;
  `internal/harness/natsfixture/fixture_test.go:126` (`connect` honours ctx); `internal/lifecycleguard/guard_test.go:282`,
  `:352`; `internal/maxdelivery/runtime_integration_test.go:114`, `:185` (a refusal reaches the client only as a missing
  reply); `output/websocket/websocket_integration_test.go:705`, `:736`; `pkg/buffer/buffer_test.go:577`;
  `pkg/lifecyclecleanup/lifecyclecleanup_test.go:60`; `processor/graph-clustering/component_integration_test.go:471`,
  `publication_integration_test.go:505`; `processor/graph-embedding/hop1_integration_test.go:642`;
  `processor/graph-index/lifecycle_integration_test.go:303`, `:311`, `lifecycle_test.go:139`;
  `processor/graph-query/lifecycle_integration_test.go:329`, `localsearch_integration_test.go:980`;
  `storage/objectstore/component_integration_test.go:194`, `stop_join_integration_test.go:167`. A `synctest` bubble's
  fake clock: `graph/readiness/watcher_test.go:569`, `:646`, `:695`; `internal/harness/probe/probe_test.go:149`, `:243`;
  `pkg/buffer/buffer_test.go:620`, `circular_test.go:255`.
- [x] 1.5 `component/lifecycle_type_test.go:33`: `realDeadline` and `readBound` go and `read` calls `Health` and
  `DataFlow` directly (decision "component's reads"). `message/generic_json_shape_test.go:165`: the child runs
  through prochost (decision "cycle-refusal child"): it keeps the stack cap, and the helper exits 42 only after
  all four cases return invalid-data errors; `Wait(t.Context())` must succeed and report 42, so a missing helper or
  any wrong result fails. Check: each test passes, and fails when its case is made wrong (a read that takes a held
  lock hangs until `go test -timeout`; a case that marshals a cycle without error, or a helper name that matches
  none, fails the parent).
- [x] 1.6 Every entry for the 25 packages leaves `ownDeadlineRecord`; after each of #987, #989 and #991 merges,
  `main` is merged and `TestNoOwnDeadlineInTests` rerun. List each retained site and its reason on the PR, using the
  task inventory (1.4), and the three bounded objectstore cleanups of 1.1 with their reason. Check: `task verify`
  passes; the PR comment's URL.
  Done after #987, #989 and #991 merged: main `4f748c5a` merged at `2c12337d`, `ownDeadlineRecord` is empty and
  `TestNoOwnDeadlineInTests` passes; the list: <https://github.com/C360Studio/semengine/pull/993#issuecomment-7701487736>
- [x] 1.7 A follow-up issue in `backlog` lists the duration-argument bounds in these packages (decision
  "duration-argument bounds"). Check: the issue's URL.

- Evidence for 1.1-1.5 at `f56df6f3`: `TestNoOwnDeadlineInTests` passes with only `processor/graph-ingest` (#991's)
  left in the record. Mutation checks, run with `go test -overlay`: with the cycle check in `message/generic_json.go:174`
  disabled, the helper overflows its 1 MiB stack and `TestGenericJSONRefusesCycles` fails with
  `cycle helper ended {Code:2 ...}, want exit 42`; with `prochost.Start` given a helper name that matches none, it
  fails with `{Code:0 ...}, want exit 42`; with `Lifecycle.Start` holding `mu` across `start`,
  `TestLifecycleReadsDoNotWaitForStartOrStop` hangs until `panic: test timed out after 45s` at its `read`. Unmutated,
  both pass.
- Review fix for 1.1 (round 1, <https://github.com/C360Studio/semengine/pull/993#issuecomment-7703150106>): in
  `pkg/graphview/integration_test.go`'s `TestIntegration_GraphViewOverRealBucket`, the raw `jetstream.KeyValue`
  delete of `beta` takes its own hour context, since a JetStream call on the test's context falls back to nats.go's
  5 s default (v1.56.0 `jetstream/jetstream.go:461`). The view waits and subscriptions keep the test's context. A
  standalone probe holding the client's next read for 6 s: test context fails at 5 s, the old 60 s bound and the hour
  both succeed. `ownDeadlineRecord` stays empty.
- Evidence for 1.7: <https://github.com/C360Studio/semengine/issues/996>, in `backlog`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Done: codex (gpt-6.3-astra, high) APPROVE at 30534895,
  <https://github.com/C360Studio/semengine/pull/993#issuecomment-7705305396>.
- [x] 2.2 Archive: `openspec archive test-968-remaining-deadlines` in one documents-only commit. Check:
  `task spec:check`.
