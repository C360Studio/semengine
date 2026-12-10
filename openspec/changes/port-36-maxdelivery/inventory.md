# Inventory: port-36-maxdelivery

base: `4b4b499dd5a9fe4f9d40af874681d1456738ffe9` (origin/main; the claim branch adds only the empty claim commit
`ed2bd67f`). Pin: `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Probes: `notes/probes.md`.

Status: written by the architect in the same run as the design, at the caller's request. It has had no independent
inventory review yet (architect contract, Required workflow step 3); the design review re-derives it.

## 1. The package at the pin

| File | Lines | Kind |
| --- | --- | --- |
| `internal/maxdelivery/observer.go` | 309 | production |
| `internal/maxdelivery/observer_test.go` | 248 | unit |
| `internal/maxdelivery/boot_order_test.go` | 651 | unit (parses `../boot/run.go`) |
| `internal/maxdelivery/observer_integration_test.go` | 385 | integration (Docker, `natsclient.NewTestClient`) |
| `internal/maxdelivery/runtime_integration_test.go` | 418 | integration (embedded `nats-server`) |

Total 2,011 (309 production, 1,702 test). Its one caller: `internal/boot/run.go:184` —
`resources.stopMaxDeliveryObserver, err = maxdelivery.Start(runtimeCtx, natsClient, metricsRegistry, logger)`.
`internal/boot` is not in this tree (`git ls-files internal/boot` is empty). The pin's capability spec is
`openspec/specs/max-delivery-observability/spec.md` (82 lines; four requirements). No pin skill or contract section
names the package (`grep -rl -i maxdelivery` over the pin's `.agents/`, `.claude/`, `docs/` outside
`docs/proposals/` and `openspec/changes/archive/`: only the spec).

## 2. Pin probes (`notes/probes.md`)

P1: unit tests five times shuffled at one CPU, and once under `-race`: pass. Coverage of the unit run 33.7%.
P2: the integration tests (Docker, nats 2.12.4; embedded nats-server for the runtime file): all pass in 13.7 s;
`TestStartFailsLoudlyWhenCaptureStreamIsMissing` took 6.38 s (natsclient's 5 s visibility wait), and the cold-node test
logged `cold node meta layer current at observer start: true` (the window it guards was closed). P3: lines the test
rules refuse or question, §3 below. The lifecycle suite was not run on the pin: `Start` returns a stop function, not an
owner with `Observe`; the port replaces it with `internal/lifecycleguard`. P4, the reviewer's run on this tree: a
user denied the consumer-create subject fails the observer's start after 5 s with a deadline error, and the refusal
shows only as the client's logged permissions violation.

## 3. Shape sweep (pin `observer.go`, and the tests)

| # | Shape | Pin `path:line` — text | Disposition |
| --- | --- | --- | --- |
| S1 | 3, 4: one-implementation interface, test-only branch | `observer.go:108` — `type telemetry interface {`; `:205` — `if err := telemetry.reportOccurrence(ctx, event); err != nil {`; `:180` — `return nil` (the only implementation never fails) | optional; taken (design D5) |
| S2 | 2: copied shell | `observer.go:259-261` — `var stopMu sync.Mutex` / `stopping := false` / `stopped := false` | required: AGENTS.md § 1 (a service keeps lifecycle state in `internal/lifecycleguard`) |
| S3 | context ownership | `observer.go:251` — `runCtx, cancel := context.WithCancel(ctx)` | required: ADR-113 |
| S4 | completed join | `observer.go:285` — `case <-handle.Closed():` (`natsclient/owned_delivery.go:223-225`: `Closed()` can close while a handler runs) | required: completed joins; `WaitConsumerHandlers` |
| S5 | API not in this tree | `observer.go:148` — `registry.RegisterCounterVec("max-delivery-observer", "exhaustions", occurrences)` | required: build; `metric-registry` spec |
| S6 | 1: second spelling | `observer.go:29` — `captureStreamName = "MAX_DELIVERY_EVENTS"`, `:36` — `advisorySubjectPrefix = "$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES"`; here `config/streams.go:173,210` | optional; kept, the proving test fails on a drift |
| S7 | naming | `observer.go:34` — `observerConsumerName = "semstreams-max-delivery-observer"`; `:130` — `Namespace: "semstreams",` | design D3 |
| S8 | nil default | `observer.go:122-124` — `return nil, errors.New("max-delivery observer requires a metrics registry")` | design D4 |
| S9 | advertised scenario no deployment reaches | pin spec "Observer telemetry fails ... THEN the observer NAKs it" | goes with S1 |
| S10 | stale doc comment | `observer.go:4-6` — `It is internal because this is framework boot plumbing, not a component` | rewritten |
| T1 | subject absent | `boot_order_test.go:27` — `productionPath := filepath.Join("..", "boot", "run.go")` | not carried (D6) |
| T2 | wall-clock negative | `observer_integration_test.go:170`, `runtime_integration_test.go:99`, `:226` — `case <-time.After(...)` | required: `docs/testing.md`, #392 |
| T3 | own deadline | `observer_integration_test.go:65`, `:286`, `:320`; `runtime_integration_test.go:47`, `:171`, `:256` — `context.WithTimeout(...)`; `:88` — `require.Eventually(` | required: #500 (work that must finish); waits become `probe.Await` under `t.Context()` |
| T3a | deadline over work that must succeed and the one call that must fail | `runtime_integration_test.go:113`, `:129`, `:147` — `ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)`: at `:113` only `EnsureStreams` must fail, but connect runs under it too; at `:129` the admin connect and `EnsureStreams` must succeed; at `:147` the admin connect, `EnsureStreams` and `UpdateStream` must succeed | required: #500; the bound narrows to the one call that must fail |
| T8 | own deadline on cluster convergence | `runtime_integration_test.go:370` — `deadline := time.NewTimer(10 * time.Second)`, ending at `:395` in `t.Fatalf("three-node JetStream cluster did not converge ...` | required: #500; `probe.Await` under `t.Context()` |
| T9 | ticker poll under the test's own deadline | `observer_integration_test.go:371` — `deadline := time.NewTicker(20 * time.Millisecond)`, polling `capture.Info` to `:383`, bounded by `:65`'s `context.WithTimeout` | required: #500; `probe.Await` under `t.Context()` |
| T4 | bind-close-bind ports | `runtime_integration_test.go:401-418` — `reserveLoopbackPorts` | required: `scripts/lint-test-ports.sh` known race |
| T5 | tests of libraries | `observer_integration_test.go:239` (object store seal), `:319` (nats.go error mapping) | not carried (#707) |
| T6 | duplicate of config's tests | `observer_integration_test.go:198`, `:213` | not carried; `config/stream_bounds_integration_test.go:81`, `config/stream_drift_integration_test.go` |
| T7 | test client not carried | `observer_integration_test.go:60` — `natsclient.NewTestClient(t,` | `natsfixture.Open` (#195) |

No `time.Sleep`, no `Skip`, no build tag but `integration`. No classification by error text (`decodeReason` uses
`errors.As`, `observer.go:68-74`). No `GenericJSON`.

## 4. The claimed gap and every spelling of the fact

The fact: "a message reached its delivery limit". Search:
`git grep -n -i 'maxdelivery\|MAX_DELIVERY\|max-delivery\|MAX_DELIVERIES\|ADVISORY'`. Production:
`config/streams.go:168-180` (the stream) and `:210`; nothing reads it:
`git grep -n 'MAX_DELIVERY_EVENTS' -- '*.go' ':!*_test.go'` finds `config/streams.go:210` only. Readers of the limit,
not of the event: `component/port_jetstream.go:129,147` (default 3; 0 keeps 3), `natsclient/stream.go:889-890`.
Adjacent signals: natsclient's `consumer_redelivered_messages` gauge (`natsclient/jetstream_metrics.go:108`); the rule
processor's own `exhausted` termination on a last delivery (`processor/rule/docs/operations.md:65`), which terminates,
so the server writes no max-deliver notice. Docs that state the gap: `docs/contract.md:129-133`,
`openspec/specs/object-store/spec.md:252`, `docs/admission-ledger.yaml:3961-3963`, `docs/repository-map.md:13`.
`ConsumeInternalStreamWithConfig` has no production caller today:
`git grep -n 'ConsumeInternalStreamWithConfig' -- '*.go' ':!*_test.go'` finds natsclient only.

## 5. Open issues naming the package

`gh issue list --state open --search <term> --limit 200` for `maxdelivery`, `MaxDeliver`, `max-delivery`,
`MAX_DELIVERY_EVENTS`, `parked`:

- #36: this change.
- #195 (natsfixture adoption): lists `internal/maxdelivery` 1 site. Done here (task 2.3); comment, not closed. Draft
  #943 closes #195 and hands this site to this PR (§7).
- #859 (graph-ingest parks after three quick retries): its body relies on "the parked record and its metric". Stays
  (graph-ingest's retry policy, beta.3); comment.
- #918, #9: name it in scoreboard and milestone text only.
- Names the word, not the package: #899, #765, #350, #876, #937, #704, #300.

## 6. The pin's decision records

Search over the 85 pin records (`docs/adr` at `8b99efe9`): `grep -l -i -e maxdelivery -e MAX_DELIVERY -e MaxDeliver
-e max-delivery -e parked` → 056 (the word "parked", not the package), 072 (`MaxDeliver` as a consumer setting), 088.
By title: 058, 075, 094, 098, 113 (this repository's). Governing:

- **ADR-088** Decision 4: a parked message leaves the readiness counters; "Operator visibility for parked messages is
  gh#742" (pin `:57-59`). The observer is that visibility. Here:
  `docs/adr/088-readiness-is-per-producer-aggregation-is-the-consumers.md:71`.
- **ADR-058** "Is it a Service?" test and R1 (`docs/adr/058-boot-lifecycle-phases.md:122-162`): governs how a
  process-lifetime citizen is composed. The pin started the observer as a boot helper, not a service.
- **ADR-113**: `Start`'s context bounds `Start` (pin `observer.go:251` derives from it).
- **ADR-112**: natsclient's handler join (`WaitConsumerHandlers`).
- **ADR-111** (`docs/adr/111-durable-execution-primitive.md:144-145`) cites `internal/maxdelivery/observer.go:1-6`.
- 075 (package admission and explicit capability composition), 094 (boot-only composition), 098 (observability by
  subject): read; none decides the observer's shape.

## 7. Open pull requests

`gh pr list --state open` at this base: #939 (`composition/cli`, #919; draft, 0 files so far; ahead in the milestone
order; will edit `docs/admission-ledger.yaml` and `docs/repository-map.md:13`); #941 (#68; documents only, its own
`openspec/changes/metric-once-tracker/`; its body says this package registers no metric behind a `sync.Once`); #926
(dependabot, a workflow file); #943 (#195; draft, documents only, its own `openspec/changes/natsfixture-open-tracker/`;
its body hands this package's `natsfixture.Open` site to this PR, so this PR merges first, as the milestone's order
puts #36 before #195). No file or capability delta overlaps.

## 8. Consumers (adopter seam inventory)

Read at each checkout's `HEAD`, recorded from `.git/HEAD` and its ref file (no git command run in a sister checkout):

| Consumer | Commit | Ensures streams | Composes services |
| --- | --- | --- | --- |
| semsource | `32050d2b12237ff672a149593bfe2c9b3c84814e` | `cmd/semsource/run.go:267` | `RegisterAll` `:414`, `ConfigureFromServices` `:433` |
| semconnect | `dff1265708910ef411ab6f85b16fd9e94663e997` | `cmd/cs-graph-backend/main.go:224` | `:238`, `:248` |
| semteams | `48b6c9f88093ebb1f53164d017faa35742e7354a` | `cmd/semteams/main.go:645` | `:716`, `:888` |
| semboids | `1fbc86a94df97c0ec301e6d8cb57ff7620c20d06` | `cmd/semboids/main.go:145` | `:416`, `:461` |

semmachina is not inventoried for this question: `docs/inventory-scope.md` scopes it to its migration brief's
surfaces. A consumer that builds its own service registry gets the boot refusal design D1 describes.

None composes the observer (03B finding 12). Today, what a consumer must know to see a parked message: that
`MAX_DELIVERY_EVENTS` exists and how to read it. Doing nothing: parked messages sit in a stream nobody reads; no count,
no log line. Where they find out: `docs/contract.md:132` ("There is no metric for parked messages yet"), a doc. What
they should have to know: nothing.

## 9. The problem shape

"A process-lifetime framework citizen every composition gets": the closest instances are the default services
`ResolveServiceConfigs` adds (`service/service_configs.go:86-90`: `component-manager`, `service-manager`, `metrics`) and
the loader's default `heartbeat` (`config/config.go:481-484`). An internal package with one importer in `service`:
`internal/logforwarderpolicy` (ledger row at `docs/admission-ledger.yaml:2889`). Not a reusable primitive; no adoption
sweep.

## 10. Collision table (a durable consumer on a framework stream)

| Dimension | Evidence |
| --- | --- |
| Semantic class | operator signal for messages a consumer stopped delivering |
| Owners | `config` (the stream, `config/streams.go:168-210`); none reads it |
| Catalogs | `frameworkStreams()` `config/streams.go:197`; no KV catalog row (a stream, not a bucket) |
| Status | none; readiness excludes parked messages (ADR-088 D4) |
| Lifecycle | the stream: `EnsureStreams` each boot; the consumer: new |
| Ownership | one durable per account, shared (pin design); natsclient refuses a second claim per connection |
| Readers | none today |
| Writers | the NATS server only |
| Recovery | stream retention 7 days / 64 MiB, discard old; the durable's acknowledgement floor survives restarts |

Intent check: no boundary moves; the package was admitted at tier 0 by Q18 (03B D13) and stays.

## 11. Every pin test and where it goes

| Pin test (file) | Here |
| --- | --- |
| `TestDecodeAdvisory` (`observer_test.go`) | carried; plus `FuzzDecodeAdvisory` |
| `TestStartRejectsNilAndCanceledContextBeforeAcquisition` | the service's lifecycle suite (`TestMaxDeliveryObserverPassesTheLifecycleSuite`) |
| `TestHandleMessageDisposition` | carried without its two NAK cases (D5) |
| `TestObserverConsumerDeclaration` | `TestObserverDeliveryIsUnlimitedAndStopKeepsTheDurable` (on the server, not the struct) |
| `TestPrometheusOccurrenceLabelsStayBounded` | `TestOccurrenceLabelsStayBounded` |
| `TestBinaryBootOrder`, `TestBootOrderDataflowRejectsMutations`, `TestRemainingBootDataflowRejectsMutations` (`boot_order_test.go`) | not carried: their subject, `internal/boot`, is not here |
| `TestStartFailsLoudlyWhenCaptureStreamIsMissing` (`observer_integration_test.go`) | `TestStartRefusedWhenCaptureStreamIsMissing` |
| `TestCaptureBeforeObserverRestart` | `TestNoticeRetainedUntilObserverStarts`, `TestObserverDeliveryIsUnlimitedAndStopKeepsTheDurable` |
| `TestObserverEmissionFailureRedelivers` | not carried: the branch it tests goes (D5) |
| `TestTwoObserversShareOneLogicalDelivery` | `TestTwoObserversShareOneDurable` |
| `TestDuplicateLocalObserverRejectsWithoutStoppingIncumbent` | `TestSecondObserverOnOneConnectionRefused` |
| `TestCaptureStreamIsBoundedDiscardOldOnFreshServer`, `TestCentralProvisionerReconcilesCaptureStream` | not carried (owner question, design D6): `config/stream_bounds_integration_test.go:81` and `config/stream_drift_integration_test.go` prove both for every framework stream |
| `TestHeldObjectStoreHandleFailsAfterBackingStreamSeal`, `TestRetryWhileStreamNotFoundToleratesARawAPIError` | not carried: nats-server and nats.go behaviour (#707) |
| `TestRestrictiveAuthorizationRuntimeContract` (`runtime_integration_test.go`) | carried on an embedded server (T3a) |
| `TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce` | carried on embedded servers, ruling (b) (T4, T8) |
| `TestThreeNodeClusterObserverStartsBeforeColdNodeAppliesAssignment` | not carried: its comment says it passes with the wait removed; natsclient's `TestConsumerSetupWaitsForStreamThatBecomesVisible` holds the proof |
