# Inventory: lifecycleguard-tracker

What #196 asks: each component and service that the SemStreams pin gives its own Start/Stop state machine keeps that
state in `internal/lifecycleguard` once ported, directly (a service) or through `component.Lifecycle` (a component;
`component/lifecycle_type.go:28` composes the guard), or its port's design says why not. Checked against SemEngine
`origin/main` at `4b4b499d` on 2026-12-10; pin lines are SemStreams `8b99efe9` as the issue body gives them.

## How the list was made

- Listed owners: the issue body (design D13 of `setup-04a-02-ingest-kernel`) and its adoption comments.
- Every production lifecycle owner in the tree:
  `git grep -nE '^func \([a-zA-Z]+ \*?[A-Za-z]+\) (Start|Stop|StartAll|StopAll)\(' -- '*.go' ':!*_test.go'
  ':!internal/harness/*'`, then each hit's body read for the call into its guard.
- Each owner's guard field: `git grep -nE '(component\.Lifecycle|lifecycleguard\.Guard)$' -- '*.go' ':!*_test.go'`.
- A copy of the state the guard keeps:
  `git grep -nE '(running|started|stopped|stopping|terminal|cleanupPending)\s+(bool|atomic\.Bool)|stopOnce\s+sync\.Once'
  -- '*.go' ':!*_test.go' ':!internal/harness/*'` has no hit.
- Suite tests: `git grep -n 'lifecycletest.Run' -- '*_test.go'`.

## Listed owners and their disposition

| Pin site (`8b99efe9`) | Tree (`4b4b499d`), guard field | Suite test | Disposition |
| --- | --- | --- | --- |
| `service/component_manager.go:102` | `service/component_manager.go:74`, guard | `TestComponentManagerPassesTheLifecycleSuite` | Adopted (PR #359) |
| `service/message_logger.go:234` | `service/message_logger.go:200`, guard | `TestMessageLoggerPassesTheLifecycleSuite` | Adopted (PR #367) |
| `processor/graph-query/component.go:177` | `processor/graph-query/component.go:34`, shell | `TestGraphQueryLifecycleSuite` | Adopted (PR #504) |
| `storage/objectstore/component.go:49` | `storage/objectstore/component.go:95`, shell | `TestObjectStoreLifecycleSuite` | Adopted (PR #437) |
| `processor/graph-embedding/component.go:298` | `processor/graph-embedding/component.go:59`, shell | `TestGraphEmbeddingLifecycleSuite` | Adopted (PR #550) |
| `output/websocket/websocket.go:157` | `output/websocket/websocket.go:49`, shell | `TestWebsocketLifecycleSuite` | Adopted (PR #592) |
| `processor/rule/processor.go:102` | `processor/rule/processor.go:91`, shell | `TestRuleProcessorLifecycleSuite` | Adopted (PR #812) |
| `processor/rule/cron_scheduler.go:54` | not in the tree | `TestRuleProcessorLifecycleSuiteWithCronRule` | No owner left (PR #826) |
| `processor/graph-clustering/component.go:646` | `processor/graph-clustering/component.go:53`, shell | `TestStopLeavesNothing` | Adopted (PR #582) |
| `processor/graph-index-spatial/component.go:187` | `processor/graph-index-spatial/component.go:38`, shell | `TestGraphIndexSpatialLifecycleSuite` | Adopted (PR #901) |
| `processor/graph-index-temporal/component.go:196` | `processor/graph-index-temporal/component.go:38`, shell | `TestGraphIndexTemporalLifecycleSuite` | Adopted (PR #902) |

"Guard" is a `lifecycleguard.Guard` field; "shell" is a `component.Lifecycle` field. The cron scheduler has no
Start/Stop of its own: the rule processor starts the cron timer last in its Start and stops it first in its Stop
(`processor/rule/processor.go:347`, `:444`), and `TestStopLeavesNothing` (graph-clustering) runs the lifecycle suite
before its own Stop check.

## Not adopting, as the issue says

- `metric.Server` (`metric/handler.go:58`, `:195`): tracks admitted HTTP requests. `TestServerLifecycleSuite`.
- `natsclient.Client`: a connection with its own close path. `TestClientLifecycleSuite`.

## Other lifecycle owners in the tree

Not on the issue's list; each already keeps its state in the guard or the shell:

| Owner | Guard field | Suite test |
| --- | --- | --- |
| `config.Manager` | `config/manager.go:59`, guard | `TestManagerPassesTheLifecycleSuite` (config) |
| `service.Manager` (`StartAll`, `StopAll`) | `service/service_manager.go:43`, guard | `TestManagerPassesTheLifecycleSuite` (service) |
| `service.BaseService` | `service/base.go:84`, guard | `TestBaseServicePassesTheLifecycleSuite` |
| `service.LogForwarder` | through embedded `BaseService` | `TestLogForwarderPassesTheLifecycleSuite` |
| `service.Metrics` | `service/metrics.go:30`, guard | `TestMetricsPassesTheLifecycleSuite` |
| `service.HeartbeatService` | `service/heartbeat.go:51`, guard | `TestHeartbeatPassesTheLifecycleSuite` |
| `service.MetricsForwarder` | `service/metrics_forwarder.go:54`, guard | `TestMetricsForwarderPassesTheLifecycleSuite` |
| `service.StorageObservabilityService` | `service/storage_observability.go:149`, guard | `TestStorageObservabilityPassesTheLifecycleSuite` |
| `rule.ConfigManager` | `processor/rule/config_manager.go:43`, guard | `TestConfigManagerLifecycleSuite` |
| graph-ingest | `processor/graph-ingest/component.go:82`, shell | `TestGraphIngestLifecycleSuite` |
| graph-index | `processor/graph-index/component.go:42`, shell | `TestGraphIndexLifecycleSuite` |
| graph-lexical | `processor/graph-lexical/component.go:46`, shell | `TestGraphLexicalLifecycleSuite` |
| graph-gateway | `gateway/graph-gateway/component.go:41`, shell | `TestGraphGatewayLifecycleSuite` |

## The message logger's resource mutex

`service.MessageLogger` admits Start and Stop only through its guard (`service/message_logger.go:263`, `:514`).
Its `lifecycleMu` (`:204`) guards what a Stop releases: subscriptions, the subscribe retry and the KV watch streams.
`watchesClosed` (`:221`) is set when a Stop begins so `openWatchStream` (`:605`), called from the KV watch HTTP
handler (`service/message_logger_kv_watch.go:100`), opens no new stream. A Stop before any Start runs no guard
cleanup, so `Stop` ends any watch stream itself (`:524`). This is resource state the guard does not hold, not a copy
of admission state.

## In-flight work

- #940 (#36, `internal/maxdelivery`): not on the issue's list. The pin's observer is a function, `Start`, that
  returns its stop function (`internal/maxdelivery/observer.go:224` at `8b99efe9`), not a state machine. The
  `AGENTS.md` rule on lifecycle state binds whatever owner #940 adds, in that pull request's review.
- #939 (#919, composition/cli): design only at `87d13b28`; it names no `Start` or `Stop`.
