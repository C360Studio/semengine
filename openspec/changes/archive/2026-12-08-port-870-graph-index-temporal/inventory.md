# Inventory: port-870-graph-index-temporal

base: 3540c525 (origin/main; the claim branch adds only an empty claim commit, f605da1f). Pin:
`8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Probes: `notes/probes.md`.

Status: written by the architect in the same run as the design, at the caller's request, as the spatial port's was.
It has had no independent inventory review yet (architect contract, Required workflow step 3); the design review
re-derives it.

## 1. The package at the pin

| File | Lines | Kind |
| --- | --- | --- |
| `component.go` | 1,182 | production |
| `query.go` | 204 | production |
| `metrics.go` | 109 | production |
| `doc.go` | 78 | production |
| 8 `_test.go` files | 2,452 | tests (2 tagged `integration`) |
| `README.md` | 160 | not Go |

4,025 Go lines in all (1,573 production, 2,452 tests). Imports: `component`, `graph`, `internal/lifecyclecleanup`,
`message`, `natsclient`, `pkg/errs`, `pkg/resource`, `metric`, `nats.go/jetstream`, Prometheus
(`component.go:4-23`, `query.go:4-13`, `metrics.go:4-9`).

## 2. What it does at the pin

- Watches `ENTITY_STATES` itself (`component.go:712-782`), latches a reset on a value that does not decode, for the
  life of the process (`:784-806`), and gates queries until the replay ends (`:895-908`).
- Keys each entity on the latest parseable `time.observation.recorded` value, else `UpdatedAt`
  (`component.go:910-974`); the predicate is a package literal (`:912`).
- Writes `TEMPORAL_INDEX`: key `YYYY.MM.DD.HH` (or `.MM` minute, or day), value one JSON object holding every entity
  of that period, read then `Update`d at the read revision or `Create`d, once, no retry (`component.go:976-1064`);
  writes `TEMPORAL_INDEX_REVERSE` (entity to key) to clear an entity's old period on a move or delete
  (`:842-866`, `:1066-1182`).
- `graph.temporal.query.range` (`query.go:41-87`): a bare `[]TemporalResult` reply (`id`, `type`), plain
  `json.Unmarshal` of `startTime`/`endTime`/`limit`, default limit 100 and no maximum, a fixed 10 s handler timeout
  (`:45`), one key listing per day (ranges up to 30 days) or per month (`:171-204`), then a `Get` per key.
- `Health` (`component.go:348-384`): `Status` is `running`, `stopped`, `graph.IndexStateResetRequired` or
  `graph.IndexStateDegraded`; `Healthy` is false after any counted error, until restart (`:376`).

## 3. Shape sweep (pin `path:line`, with disposition in design D9)

1. Second spelling: the observation predicate `component.go:912` — `const predicateObservationRecorded =
   "time.observation.recorded"`, spelled again by the pin's examples (`examples/processors/iot_sensor/vocabulary.go:30`,
   `weather_station/vocabulary.go:26`), with no `vocabulary` constant here (`git grep -n 'time.observation'` finds
   none). The period key's grammar three times, and they disagree: written at `component.go:978-990` — `func (c
   *Component) calculateTimeBucket(ts time.Time) string {`, parsed at `query.go:154-161` — `func
   parseTimeBucketKey(key string) (time.Time, error) {` (hour only), listed at `query.go:171-204` — `func
   generateTemporalPrefixes(` (P6). The period value's shape written as a `map[string]interface{}`
   (`component.go:998-1045`) and read by two other decoders (`query.go:121-127`, `component.go:1091-1132`). Health
   `Status` spelled with the readiness envelope's state constants (`component.go:364`, `:367`): #110 item 3.
2. Copied shell: `component.go:168-217` — `type Component struct {` (lifecycle flags, `Health`, `DataFlow`,
   `Initialize`, `Start`, `Stop`, cleanup, `:348-705`; the watch loop and reset latch, `:712-806`), the pattern
   ADR-108 replaces (#109).
3. One-implementation layer: `component.go:163-165` — `type entityStatesWatcher interface {`; test hook
   `component.go:216` — `subscribeForRequests func(...)`, read at `query.go:17-20` (a back door: tests swap the
   transport).
4. Exported, no reader: `query.go:35` — `type TemporalResult struct {` (no reader here; replaced by
   `graph.TemporalHit`, `graph/query_search_types.go:95`). Config read by no behaviour: `component.go:35` —
   `Workers int` (read only in a log line, `:604`), `component.go:36` — `BatchSize int` (never read), both validated
   (`:83-91`). Unreachable code: `parseTripleTime`'s `time.Time`, `int64` and `int` cases (`component.go:958`,
   `:968-971`; P8). Advertised and absent: `doc.go:22-24` and `README.md:21-24` ("batch processing"); `doc.go:49-51` and
   `README.md:80-84` (key formats the code does not write); `README.md:88-101` (a value shape the code does not
   write); `doc.go:77`, `README.md:133-145` (graph-gateway reads `TEMPORAL_INDEX`; "time bucket" and "recent"
   queries: no such reader or verb); `day` resolution (P6); `README.md:155-160` (health from bucket access, not what
   `Health` reads).
5. Classification by error text: none (`grep -n 'strings\.\|err.Error()' component.go query.go metrics.go` is empty).

Also: `metrics.go:47-85` registers once per process (`sync.Once`), ignores what `Register*` returns and falls back to
Prometheus' global registry (`:77-81`), against the `metric-registry` spec. Defects found: P4 (a period over the
server's payload limit silently loses entities and lowers `Healthy` for good), P5 (limit cut unmarked and by write
order), P6 (`day` answers nothing), P8 (NaN, infinite and huge numbers indexed at absurd or unreachable times; a
number's fraction dropped), P9 (sub-second times lost), P10 (unknown keys, any limit, start after end, unbounded
range listing), P12 (an unusable observation silently replaced by write time), P15 (sticky `reset_required`), P17
(unknown config keys; `TEMPORAL_INDEX_REVERSE` written but not declared). No `GenericJSON` is built (`grep -n
GenericJSON` empty), so no `adapt` item for #9.

## 4. What exists here (base 3540c525)

- Verb table: `graph/query_verbs.go:40-42` — `const ResponderGraphIndexTemporal = "graph-index-temporal"` (its doc
  says the component "arrives with a later change"); `:111-112` — `{Name: "range", Subject:
  "graph.temporal.query.range", Responder: ResponderGraphIndexTemporal,` enveloped, `TemporalData`; graph-query's own
  `temporal` row, `:151-152`.
- Types: `graph/query_search_types.go:95` — `type TemporalHit struct {` (`entity_id` only); `:101` — `type
  TemporalData struct {` (`results`, `truncated`; no count of entities left out); `:110` — `type TemporalRangeRequest
  struct {` (`start_time`, `end_time` as `time.Time`, `limit`, `MinRevisionField`), tested by
  `graph/query_search_types_test.go:34-41`, `:89`. Its doc (`:106-109`) says "the entities that changed from StartTime
  to EndTime".
- Buckets: `graph/constants.go:24-29` (`BucketTemporalIndex`, `BucketTemporalIndexReverse`);
  `graph/kvcatalog/kvcatalog.go:180-183`; `kvcatalog_test.go:191-192`. No production reader: `git grep -n
  'TEMPORAL_INDEX\|BucketTemporalIndex'` finds only those.
- graph-query: `processor/graph-query/query.go:37` — `"temporal":  {graph.ResponderGraphIndexTemporal, "range"},`;
  `:164-165` (`temporal_enabled`); `config.go:38-41`; `revision_integration_test.go:220` (a stub temporal reply);
  `MIGRATION.md:214` (the temporal row's reply fields).
- Follower pieces (#890, #891 closed): `graph/follower/follower.go:82-118` (`Config`; `Key` is the producer and the
  gauges' subsystem), `query.go:32` (`QueryPosition`), `:53` (`Position.Reply`), `serve.go:24` (`ServeQueries`),
  `inputs.go` (`InputPort`, `CheckInputs`), `damaged.go` (`ReportDamaged`). `graph/query_request.go:16`
  (`DecodeQueryRequest`).
- Readiness keys: `graph/readiness/watcher.go:47-69`; no temporal key (`grep -n -i temporal graph/readiness/*.go`
  empty).
- Vocabulary: `vocabulary/predicates.go:30-37` (geo constants); no time predicate (the pin's `TimeLifecycle*` were
  dropped as dead, `openspec/changes/archive/2026-10-05-setup-04a-01-floor/surface-audit.md:349-352`).
- Models: `processor/graph-index-spatial` (`component.go:21-263`, `config.go:24-108`, `index.go:93-238`,
  `query.go:15-140`), `processor/graph-lexical/config.go:63-68` (negative startup waits).
- Composition: the second-responder check reads declared `nats-request` inputs (`composition/analyze.go:245-310`);
  smoke stack registers spatial (`internal/smoke/stack_integration_test.go:94-95`, `:125-138`), not temporal.
- Stale text naming the responder as absent: `graph/query_verbs.go:40-41`, `graph/query_search_types.go:12-13`,
  `graph/README.md:67`, `processor/graph-query/doc.go:37-38`, `processor/graph-query/README.md:20`,
  `processor/graph-query/MIGRATION.md:152`, `docs/repository-map.md:13`, `docs/admission-ledger.yaml:4551`,
  `.agents/skills/query-pattern/SKILL.md:38`.

## 5. Every spelling of a component's state word (#110 item 3)

| Spelling | Words | Where | Read by |
| --- | --- | --- | --- |
| `component.HealthStatus.Status`, a `string` | `running`, `degraded`, `stopped` | written only by `component/lifecycle_type.go:106`, `:118`, `:121` (every component's `Health` delegates to it: `git grep -n -A4 'Health() component.HealthStatus'`) | `processor/graph-ingest/readiness.go:119`, `storage/objectstore/input_check.go:107` (`!= "stopped"`); on the wire in `health.component.<name>` (`service/component_manager_lifecycle.go:248-252`) |
| tests of that field | `healthy`, `degraded`, `unhealthy` as "valid values"; the field asserted to be `string` | `component/discovery_status_test.go:16-36`, `:244-255` | — |
| `health.Status.Status` | `healthy`, `degraded`, `unhealthy` | `health/helpers.go:10-32`, `health/status.go:97-100` | `health/status.go:43`, `:48`; `service/component_manager_http.go:323-326` (503 unhealthy, 200 degraded) |
| `graph.IndexState` | `building`, `ready`, `degraded` | `graph/index_status.go:139-160` | the readiness envelope |
| `component.State` | `created`, `initialized`, `started`, `stopped`, `failed` | `component/lifecycle.go:10-41` | the service manager's component record |
| `service.Status` | `stopped`, `starting`, `running`, `stopping` | `service/base.go:22-45` | `/services` |
| `/readyz` snapshot | `starting`, `ready`, `not_ready`, `failed`, `stopping` | `service/service_manager_http.go:469-525` | `/readyz` (reads `Healthy`, never the word, `:519-525`) |

`reset_required` is written nowhere here: `git grep -n 'ResetRequired\|reset_required' -- '*.go'` finds only the
error code `graph_state_reset_required` (`graph/state_contract.go:14`). ADR-109's amendment of 2026-11-19
(`docs/adr/109-ready-after-boot.md:5-11`) removed it as a state; the pin's temporal `Health` is its last writer.
`health.FromComponentHealth` reads `Healthy` only (`health/status.go:94-122`; spec `health-status`, "A component's
report becomes unhealthy whenever it is not healthy"), so a degraded component is `unhealthy` and 503 on
`/components/health`; `/readyz` is 503 too, since it reads `Healthy` (`service/service_manager_http.go:519-525`;
ADR-109 Decision 2). Proposed names absent: `gopls workspace_symbol -matcher=fuzzy HealthState` finds only test
functions; `git grep -n -w
'HealthRunning\|HealthDegraded\|HealthStopped\|TimeObservationRecorded\|KeyGraphIndexTemporal\|UnusableTimes'` is empty.

## 6. Open issues naming the package

`gh issue list --state open --search` with `temporal`, `graph-index-temporal`, `TEMPORAL_INDEX`, `HealthStatus`,
`reset_required` and `components/health`, each hit read. Kept: #870 (this port), #110 (item 3), #109 (temporal's
half), #141 (`component.go:1054`, `:1138`), #892 (names temporal as a coming bucket owner), #196
(`component.go:196`), #195 (temporal's 3 test clients), #888 (the per-key revision guard written again), #871
(milestone order before #110; its claim #903 touches readiness gauges). Names the word, not the package: #36, #486,
issues #899, #844, #894, #877, #9. Not found by those searches, named by the design read: #885 (graph-lexical's second
instance; this port applies its fix as spatial did), #889 (inputs declared by the operator; not waited on).
Dispositions: design § Issues.

## 7. Overlapping pull requests

`gh pr list --state open`: #902 (this claim) and #903 (#871, out of draft on 2026-12-08; files
`openspec/changes/fix-871-readiness-under-load/` with a `graph-readiness` spec delta, `graph/readiness/gauges.go` and
its test, and the READMEs of graph-embedding, graph-index and graph-ingest, `gh api
repos/C360Studio/semengine/pulls/903/files`). No file overlap: this port adds a constant in
`graph/readiness/watcher.go`. Whichever is ready first merges first; the other merges `main`. #903's design exports a
staleness gauge from `readiness.Gauges.Set`; this port's follower gets it through `follower.Config.Key` with no change
here.

## 8. Decision records

Pin ADRs naming the package or its buckets (`git -C <semstreams> grep -n -i -e graph-index-temporal -e TEMPORAL_INDEX
-e 'temporal index' -e 'time bucket' -e observation.recorded 8b99efe9 -- docs/adr`, then every ADR naming
`temporal`, each hit read): ADR-065 (`065-predicate-index-composite-key-sharding.md:144`, temporal as a
prefix-enumeration precedent), ADR-068 D1 (`068-graph-retention-deletion-lifecycle.md:195-199`: live buckets, the two
temporal ones named, carry no TTL), ADR-073 (`073-graph-ingestion-retention-contract.md:131`, `:144-146`, `:164`:
temporal's reverse index is "the template" for self-cleaning a composite-keyed store), ADR-081
(`081-graph-view-subscription.md:45`, temporal's raw watch), ADR-084 D4 (`084-...:116`, here `docs/adr/084-...`:
temporal's `index_not_ready` means responder up / watcher health), ADR-079
(`079-per-entity-poison-response-authoritative-surface.md:38-47`: Decision 3, a projection owner keeps sticky whole-view
reset-required semantics with restart recovery; `:70`: operators alert on the poisoned-entities gauge and "degraded
Health"; superseded here for projections by the 2026-11-19 amendments, `docs/adr/109-ready-after-boot.md:5-11` and
`docs/adr/108-processor-shell.md:12-21`; #110's comment from #318 cites its Decision 3), ADR-062 (`:62`, fusion's
`TemporalRange` through `graph.query.temporal`; fusion here carries none, `git grep -n -i temporal pkg/fusion` empty).
ADR-047 and ADR-059 use the word for other things. Here: ADR-108 Decision 6 (`docs/adr/108-processor-shell.md:155-159`;
amendment `:23-29`, "Temporal decides its own bucket in its own design") and Decision 7 (`:166-167`, temporal publishes
its own key); ADR-110 Decision 7 and Q1 (`docs/adr/110-write-seam.md:160-166`, `:181-184`: temporal's read-modify-writes
`:1054`, `:1138` use `UpdateWithRetryRead`); ADR-109 Decision 2 (`:97-141`: stuck states lower `Healthy`, the error
count does not, temporal applies it at its port) and its amendment (`:5-11`). ADR-068 and ADR-073 are not carried in
`docs/adr` (`ls docs/adr`), nor is ADR-079.

## 9. Consumer seam

- semconnect (`dff12657`, the commit the 03B admission names, `setup-03b-contract-boundary/design.md:226`): registers
  the component (`cmd/cs-graph-backend/main.go:30`, `:127`) and composes it with `ports.outputs` on `TEMPORAL_INDEX`,
  `time_resolution` `hour`, `workers` and `batch_size` in two files (`deploy/semstreams.json:81-94`,
  `conformance/compose.semstreams.config.json:81-94`). It calls no temporal verb and writes no
  `time.observation.recorded` (`grep -rn` for `graph.temporal.query`, `graph.query.temporal`, `observation.recorded`
  over its Go files: none). Admission: tier 0 for this composition (03B Q8, D9, `design.md:226`, `:696`).
- semsource (`32050d2b`): lists `graph.query.temporal` among subjects a stream must not capture
  (`cmd/semsource/run_test.go:325`) and purges `TEMPORAL_INDEX` and `TEMPORAL_INDEX_REVERSE` at cutover
  (`internal/cutover/buckets.go:31-32`); calls no verb.
- Component authors outside: every consumer component builds its own `HealthStatus` with `Status` from a `string`
  variable holding `"running"` or `"stopped"` (`grep -rn 'Status: *status,'` then each hit read). semsource
  (`32050d2b`), 14: `processor/{cfgfile,video,git,ast,url,audio,image,objectstore,doc}-source/component.go`,
  `processor/source-manifest/component.go:750`, `processor/supersession/component.go:449`,
  `processor/mcp-gateway/component.go:247`, `processor/code-context/component.go:612`,
  `storage/filestore/component.go:145` (e.g. `processor/git-source/component.go:642-652`). semconnect (`dff12657`), 2:
  the builder `gateway/cs-api/component.go:309` and a reader, `gateway/cs-api/handlers.go:345-347`, which copies
  `h.Status` into its own `struct{ Status string }`. semboids (`1fbc86a9`), 1: `internal/sim/component.go:434-444`. None
  delegates to `component.Lifecycle`.
- semsource's `internal/cutover/buckets_test.go:19-40` (`TestFrameworkBucketsAreClassified`) compares its bucket list
  with `kvcatalog.KVCatalog()` and fails on a listed bucket the catalog no longer has (`:37-39`).
- semteams' example configuration names `graph.query.temporal` (`configs/examples/bm25-semantic-search.json:150`);
  semteams is inventoried only for rule, lifecycle and agentic seams (`docs/inventory-scope.md`), so not read further.
