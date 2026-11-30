# Inventory: rule-core-09-message-input

base: 44be307de6ecd586e7b8e4e38f5a7952c6779764 (empty claim commit on `claude/rule-core-09-message-input`, on origin/main
ef1a34b965b35b3a0613133c70570316a1d7b470; draft PR #816). Pin copy: `git archive 8b99efe9` of SemStreams, unpacked to a
scratch directory (local only). Consumers, files only: semteams c8571b341085c120bedd6b0a17e8ee2dfa8edfcc, semboids
37dbdb088438a2601c8556d012ab2c33bec85da2 (both unchanged since PR 8's inventory). Architect: claude (claude-opus-5-5).

Question: what PR 9 of the rule-core split carries ("message path: NATS and JetStream inputs, decode, settlement, the
fire path", `archive/2026-11-25-design-rule-core-split-plan/split.md:19`), against that plan's PR 9 corrections
(`split.md:72-79`), owner decisions 1 and 2 (`design.md:25-66`), the forwards on #788 (PR 7's and PR 8's comments), the
two judge rulings on #812, what PRs 3-8 sent forward (§ 15), and the four open follow-ups #811, #813, #814, #815 (§ 16).
Repositories read (`docs/inventory-scope.md`): this one, the pin, semteams and semboids (symbol and config level).

Track: expected `design` (the change edits `rule-processor`'s "nothing is accepted that cannot run" and "holds
nothing running" requirements, and the consumer allowlist in `harness-boundaries`; more than one capability). Lifecycle
owner: `Processor`, PR 8's; PR 9 adds its first continuing work (the run context and the inputs), no new owner.

## 1. Size (measured at the pin)

Ranges from the split plan (`split-plan/inventory.md:36-37`) and PR 8's inventory § 1; ~ marks an estimate.

| Production (pin) | Range | Lines | Notes |
| --- | --- | --- | --- |
| `message_handler.go` | `:18-245` | 228 | holds `snapshotRules` `:15-34` (20), `shouldFireAction` `:36-46` (11, superseded by PR 7, § 16), the message cache write `:87-94` (8, key dropped by PR 8), the graph-event leg `:206-232` (~27, decision 1), and `:235-245` (11), the doc comment of PR 10's function |
| `message_handler.go` | `:389-505` | 117 | `matchesRuleSubject` `:388-409`, `extractEntityID` `:411-446`, `extractMessageData` `:448-462`, `recordError` `:464-505` |
| `message_handler.go` | `:364-366` | 3 | `hasStatefulRuleActions`, inside PR 10's range, read by the message path (`:134`) |
| `processor.go` | `:1039-1189` | 151 | `setupSubscriptions` `:1039-1091`, `setupJetStreamConsumer` `:1093-1153`, `waitForStream` `:1155-1186` |
| `processor.go` shell ranges | fields `:153-157`, `:239`, `:580-583`; `Start` `:937`; cleanup steps `:1272-1302`, `:1322-1324` | ~60 | input fields and teardown that PR 8 left (PR 8 inventory § 1) |
| `publisher.go` | `:175-231` | 57 | `publishRuleEvent` (PR 4's forward) |
| `metrics.go` | the seven message-path collectors (`:91`, `:98`, `:105`, `:112`, `:155`, `:169`, `:183` and their fields) | ~55 | PR 8 D9 moved them here |
| `status.go` | `TotalEvaluations`, `TotalTriggers` (`:9-10`) | 2 | PR 8 reduced `DebugStatus` to two counts |
| **total** | | **~673** | of which ~70 are superseded or dropped by earlier rulings (rows 1, 2) |

| Test (pin) | Range | Lines | Input it needs |
| --- | --- | --- | --- |
| `message_handler_test.go` | whole | 55 | none (`hasStatefulRuleActions` truth table) |
| `rule_event_notification_test.go` | whole | 51 | none (`publishRuleEvent` shape) |
| `rule_integration_test.go` | helpers `:1-70` | 70 | — |
| `rule_integration_test.go` | `:343-407` JSONDSL | 65 | none: asserts `GetRuntimeConfig()["rule_count"]` (`:404-405`), PR 12's surface |
| `rule_integration_test.go` | `:408-503` Prometheus | 96 | NATS input (`:423`, publish `:485`); reads `GetRuleMetrics` (`:495`), dropped by PR 8 D9 |
| `rule_integration_test.go` | `:660-775` GraphIntegration | 116 | NATS input (`:671`, publish `:757`); its one assertion is conditional on graph integration (`:765-768`) |
| `rule_integration_test.go` | `:776-964` TransitionOperator_UpdateKV | 189 | **entity input**: `EntityWatchBuckets` (`:860`), KV puts (`:903`, `:930`); PR 5 forwarded `:773-930` to PR 9 (§ 15) |
| `rule_integration_test.go` | `:71-221`, `:504-659`; `:222-342` | 307; 121 | PR 10; PR 12 |
| `payload_projection_test.go` | `:302-428` | 127 | none (PR 6's forward) |
| `payload_projection_integration_test.go` | whole | 279 | NATS input (`:69`), `rule_events` output (`:72`) (PR 6's forward) |
| `fire_every_n_events_test.go` | `:108-182` | 75 | none; the gate-pass metric (PR 7's forward) |
| `lifecycle_owner_test.go` | `:118-158` | 41 | none: a fake handle in private fields (§ 10 F17); the split plan re-proves it through `Start`/`Stop` |
| **message-path total** | | **~1,054** | excluding PR 10/12 rows and the entity-input test |

Carried pin lines, at most ~673 + ~1,054 ≈ 1,730, under the 3,000-line guide; the plan's 510 + 1,070
(`split.md:19`) is the same order. Docs on main that say "no input" and change with the first input (§ 5):
`processor/rule/README.md:10-16`, `docs/configuration.md:7`, `:45`, `:71-74`, `:131-134`, `:179`, `docs/operations.md:6`,
`:13`, `:26`, `:68`, `:99-100`, `docs/actions.md:9`, `doc.go:122-125`.

## 2. Pin probe (local commands; scratch copy)

- Unit: `go test -count=1 -race -cpu 1 -run '^(TestHasStatefulRuleActions_OnRecoveryOnly|
  TestHasStatefulRuleActions_TruthTable|TestPublishRuleEventNotificationContract|
  TestMessagePathSubstitutesTypedPayloadFieldsIntoActions|TestActionGatePassMetricCountsAdmittedMatches|
  TestActionGatePassMetricRecordsAdmissionBeforeExecutionFailure|TestRuleCleanupDrainsJetStreamBeforeCancel)$'
  ./processor/rule/`: 7 pass. Same with `-count=5 -cpu 1 -shuffle=on`: ok, 35 passes, seed 1796048116819538000.
- Integration: `go test -tags integration -count=1 -race -cpu 1 -run '^(TestIntegration_JSONDSLRuleLoading|
  TestIntegration_PrometheusMetrics|TestIntegration_TransitionOperator_UpdateKV|
  TestIntegration_RuleReadableProjectionProductionLifecycle|TestIntegration_GraphIntegration)$' ./processor/rule/`: 5 pass.
- Lifecycle suite at the pin: `TestIntegration_RuleStandardLifecycle`: pass. It runs the default configuration
  (`lifecycle_integration_test.go:56-62`, a KV input only), so it exercises no message input.
- No pin test drives the rule processor's JetStream input: `grep -ln -E 'JetStreamPort|"kind": *"jetstream"|
  setupJetStreamConsumer' processor/rule/*_test.go`: 0. The JetStream path (`processor.go:1093-1153`) is untested there;
  its only drain test is the fake-handle one (`lifecycle_owner_test.go:118`).
- Test text in the PR 9 test ranges: `time.Sleep` 5 lines (`rule_integration_test.go:475`, `:489`, `:726`, `:747`,
  `:761`), 2 more in the entity-input test (`:886`, `:906`); `require.Eventually` own deadlines
  `payload_projection_integration_test.go:194`, `:265`, `:273`, `rule_integration_test.go:935` (#502's class);
  wall-clock deadlines `lifecycle_owner_test.go:141`, `:154` (`time.After(time.Second)`). `t.Skip`: 0. Build tags:
  `integration` only (`rule_integration_test.go:1`, `payload_projection_integration_test.go:1`).
- Context in the carried production ranges: no `context.Context` field; `context.Background|TODO|WithoutCancel`: 0;
  `setupSubscriptions(runCtx)` (`processor.go:937`) passes the run context to setup only. Handlers get the client's
  contexts (`:1076`, `:1139`), not the run context.
- Behaviour cited later (read, not run, unless marked):
  - P1, every JetStream delivery is acknowledged after the handler returns, whatever happened: `processor.go:1140-1141`
    — `rp.handleMessage(msgCtx, subject, msg.Data())` / `if ackErr := msg.Ack(); ackErr != nil {`.
  - P2, a decode failure is logged and dropped: `message_handler.go:67-70` — `baseMsg, err := rp.decoder.Decode(data)`
    / `rp.recordError(fmt.Sprintf("failed to unmarshal BaseMessage: %v", err))`; then P1 acks it.
  - P3, a stateful evaluation error is logged at Warn and dropped: `message_handler.go:151-152`; then P1 acks it.
  - P4, while the entity-watch guard is degraded, every message is dropped unevaluated (`message_handler.go:81-83`,
    `:186-188`; `entity_watcher.go:70-72`); then P1 acks it.
  - P5, the message key: a `*message.GenericJSONPayload`'s `Data["entity_id"]` string, else `msg.ID()`
    (`message_handler.go:433-446`), on purpose not from the payload's rule fields (`:415-432`).
  - P6, every message rule subscribes to `>` (`expression_factory.go:112-115`), so every message rule is evaluated for
    every message of every input port (`message_handler.go:100-109`); an entity rule never is (`:102-104`).
  - P7, a message is handled inline in the subscription callback (`processor.go:1076-1078`, `:1139-1141`); nothing
    orders two inputs, and no key lane exists on the message path.
  - P8, `Stop` drains the consumers, waits on `Closed()`, then cancels (`processor.go:1276`, `:1298`, `:1323`).
  - P9, the JetStream consumer is named for its subject only: `processor.go:1115` — `consumerName :=
    fmt.Sprintf("rule-processor-%s", sanitizedSubject)`; `AutoCreate: false` (`:1136`); the stream is awaited up to 30
    tries (`:1155-1186`).
  - P10, the JetStream handler's context ends 30 s after delivery: the pin's `StreamConsumerConfig`
    (`processor.go:1127-1136`) sets no `MessageTimeout`, and the port consumer defaults it (pin
    `natsclient/stream.go:615-617` — `messageTimeout = 30 * time.Second`; main `natsclient/stream.go:667-669`, applied
    at `:694`). Actions still running then see an ended context, and P1 acknowledges the delivery anyway. Code path
    read at the pin and on main; what nats.go does is not involved, so no library probe is needed.
  - P11, a handler panic skips P1's `Ack`; natsclient recovers it and Naks the delivery (pin `natsclient/stream.go:767-773`
    — `_ = msg.Nak()`; main `natsclient/stream.go:833-845`, which also counts `handler_panic`), so it is redelivered up
    to `MaxDeliver` (default 3) after whatever effect it had. This is the raw-handler contract. The `transport-client`
    spec's "Settlement follows the decision" (`:25-51`: a panic is quarantined, never acknowledged) covers the delivery
    helpers only (`SettleDelivery`, `ConsumeDeliveryWithHeartbeat`, `delivery_settlement.go:80-82`, `:278-310`), not a
    handler passed to `ConsumeStreamWithConfig`. Code path read; no library timing involved.

## 3. Category 1: the claimed gap

- "The processor reads no input": `processor/rule/processor.go:196` — `func (p *Processor) InputPorts()
  []component.Port { return nil }`; `config.go:110` — `// shortcut: every input port is refused, until the processor
  reads messages and watches entities`; `processor.go:125` — `// shortcut: every enabled rule is refused, until the
  processor reads messages and watches entities`. Spec: `rule-processor/spec.md:65-80`, `:95-103`.
- "Nothing calls the evaluation": `git grep -n '\.evaluate(' -- processor/rule ':!*_test.go'`: 0. `evaluate`
  (`evaluation.go:180`) and `recordStep` (`:72`) have test callers only.
- "Nothing decodes a message here": `git grep -n -E 'NewDecoder|PayloadRegistry' -- processor/rule`: 0. The factory
  reads `deps.NATSClient` and `deps.MetricsRegistry` only (`register.go:96-104`). Precedent that refuses a nil registry:
  `processor/graph-ingest/component.go:271-272`.
- "The unreadable-payload metric is missing": `message_match.go:44` — `// shortcut: logged only; a per-rule, per-type
  metric comes with the rule processor's metrics`. Its home, `matchMessage` (`message_match.go:24`), has test callers
  only (`matches_test.go:409`, `:417`; `message_match_test.go:104`); the evaluation matches through `r.match`
  (`evaluation.go:95`), which does not report. PR 8 D9's premise "PR 9, the first caller of `matchMessage`" holds only if
  PR 9 calls it.
- "Nothing settles a delivery or names a consumer for the rule processor": `git grep -n -E 'Ack\(|Nak|Term\(|
  ConsumeStream|Subscribe\(' -- processor/rule ':!*_test.go'`: 0.
- "`total_triggered` is wrong": its pin readers are gone on main. `GetRuleMetrics` (pin `processor.go:1441-1474`) was
  dropped (PR 8 D9, no reader) and `DebugStatus` is two counts (`processor.go:78-83`). The split plan's correction
  (`split.md:76-77`) names a surface main no longer has.
- "`fire_every_n_events` must gate the message path": already done by the evaluator, per rule and key
  (`fire.go:173-178` — `if n := r.def.FireEveryNEvents; gates.everyN && n > 1 {`), PR 7 D5; #788 comment 1 says the
  correction is superseded.
- "`vocabulary/rulepacks` must be replaced": main has no such package (`ls vocabulary/`); its one pin reader in the
  PR 9 files is `rule_integration_test.go:820`, inside the entity-input test (§ 1). semteams names it only in comments
  and a test (`cmd/semteams/main.go:77`, `vocab/vocab.go:242`, `test/contract/predicate_contract_test.go:758`, `:886`).

## 4. Category 2: every current spelling

- **A message's key** (the evaluation's `key`): pin `extractEntityID` (P5); main `evaluation.key` (`evaluation.go:19-21`,
  "the message's key on the message path"); `StateTracker.stateKey` accepts any literal KV key (`state_tracker.go:127`;
  doc `:123-126`, "the message path keys by message ID"); `ExecutionContext.EntityID` is set from it
  (`evaluation.go:84`) and read by the lifecycle actions (`builtin_lifecycle.go:55`, `:83`, `:104-108`), the triple
  actions' default subject (`builtin_run.go:134-138`) and the publish message's `entity_id` (`builtin_run.go:116`;
  `docs/actions.md:129`). A decoded message keeps the sender's ID (`message/base_message.go:246`), so a redelivery has
  the same key.
- **A message's fields for rules:** one home, `ruleFields` (`message_match.go:67`); pin `extractMessageData`
  (`message_handler.go:459-462`) reads it too; PR 6's note says PR 9's action data is its second caller.
- **Matching a message:** two paths on main: `matchMessage` (`message_match.go:24`, reports unreadable) and
  `recordStep`'s `r.match` (`evaluation.go:95`, with `$prev.*`). Pin: `ruleInstance.Evaluate` (`message_handler.go:118`)
  then the stateful evaluator matches again (`:145-150`).
- **Every-N:** pin `shouldFireAction` with per-rule in-memory counters (`message_handler.go:36-46`, `:189-202`); main
  `fire.go:173-178` (per key, stored). Cron's is PR 11's.
- **Which rules a message reaches:** pin `matchesRuleSubject` (`message_handler.go:389-409`) over `Subscribe()`, which
  is `>` for every message rule (P6); main has no subject list on a rule (`git grep -n -i subscri --
  processor/rule/load.go processor/rule/definition.go`: 0); `entity.pattern` separates the two kinds (PR 6 D6;
  `rule-matching` spec `:69-79`).
- **NATS subject matching:** pin `matchesRuleSubject` (literal or `.>` prefix only, `:394` — `// Simple wildcard
  matching - in production, use proper NATS subject matching`); main `internal/flowgraph/flowgraph.go:412` `matchTokens`
  (`*` and `>`), unexported; main publisher matches exactly (`publisher.go:56`); `builtin.go:162-165` matches one
  family by tokens.
- **Settlement of a JetStream delivery:** pin always `Ack` (P1); main `natsclient.SettleDelivery` /
  `SettleDeliveryWithRetry` (`delivery_settlement.go:278`, `:290`) and `ConsumeDeliveryWithHeartbeat` (`:310`), used by
  graph-ingest (`keyed_ingest.go:228`, `:234`); objectstore settles by hand from a class table
  (`storage/objectstore/write.go:106-145`, `classifyWriteDisposition`).
- **What the evaluation returns, the input settlement decides on** (main `evaluation.go`, `fire.go`):

  | Outcome of `evaluate` | Where | Before or after the effect |
  | --- | --- | --- |
  | record read fails (not "not found") | `evaluation.go:184-188` | before: nothing ran, nothing saved |
  | lifecycle lookup fails (entity path only; `ev.entity` is nil on the message path) | `:89-93` | before |
  | match error (unfilled value, evaluation error) | `:95-98` | before |
  | replayed revision, or replayed and not matching: nil, nothing saved | `:79-82`, `:99-101` | no effect |
  | no list selected (not matching and was not, or no transition): record saved, nil | `:129-130` | no effect; still a write |
  | cooldown holds: nil, nothing saved | `:142-143` | no effect |
  | every-N stops an entry: record saved, nil | `:144-150` | no effect |
  | list ran; an action or its `when` failed: logged, counted in `action_failures_total`, list goes on, record saved, **nil** | `fire.go:208-245`, `:267` ("the failure is reported, not retried"); `evaluation.go:139-152`, `:196-200` | after |
  | a deny stops the list: saved, nil | `fire.go:191`, `:231-241` | after |
  | save fails, or meets a changed record (`errs.ErrRevisionMismatch`) | `evaluation.go:196-199`; doc `:166-175` ("an action runs at least once") | after |

  So a failed `publish`, `update_kv` or lifecycle action (triggers: a missing or full stream, a transient KV error)
  returns nil, and the pin's always-Ack (P1) acknowledges it: lost with a log line and the failure counter. A Nak on an
  after-the-effect error runs the actions again, which ADR-111 Decision 3 forbids for an effect that is neither
  idempotent nor fenced (`111-…md:92-105`).
- **Error classification on this path:** pin `recordError` by text (`message_handler.go:465-495`); main executor
  `action_failures_total{action_type,class}` from `errs` (`fire.go:345-372`); `errs.ErrRevisionMismatch` for the save
  conflict (`evaluation.go:171-175`; `natsclient.IsKVConflictError`).
- **Input counters:** pin `messagesEvaluated`, `errorCount`, `lastActivity` (`message_handler.go:57-59`, `:85`, `:466`;
  `processor.go:494`, `:529-542`); main `component.Lifecycle.CountInput` / `CountError` (`component/lifecycle_type.go:149`,
  `:159`), read by `DataFlow` and Health's `ErrorCount`.
- **A JetStream input consumer's name:** pin `rule-processor-<subject>` (P9); graph-ingest `graph-ingest-<subject>`
  (`consume.go:95-98`); objectstore `objectstore-<instance>-<subject>`, hashed on collision
  (`storage/objectstore/binding.go:26-94`).
- **Waiting for a stream:** pin `processor.go:1155-1186`; graph-ingest `consume.go:184`; objectstore `component.go:463`.
- **The rule-event notification's port:** chosen by the port name `rule_events` (pin `publisher.go:179`), beside the
  publisher's port-kind routing (main `publisher.go:36-49`).

## 5. Category 3: adjacent claims

- Open PRs (`gh pr list --state open --json number,title,isDraft,changedFiles,files`, 7): #816 (this claim, 0 files);
  **#817** draft, `fix-811-813-rule-load-conditions` (Closes #811, #813): files under
  `openspec/changes/fix-811-813-rule-load-conditions/` and a `rule-definitions` delta; its proposal names
  `processor/rule/load.go`, its tests and `processor/rule/docs/{configuration,conditions}.md`, so it shares
  `docs/configuration.md` with PR 9 (§ 1) and, if PR 9 revisits PR 6 D6's message-rule check, `load.go`. **#761**
  (nats.go 1.55.0 to 1.56.0, `go.mod`, `go.sum`): every library claim in § 12 is measured at 1.55.0 (`go.mod:18`).
  #760, #763 (`go.mod`), #762 (workflows), #764 (`package*.json`): no shared file. The design states the order.
- Specs: `rule-processor` `:65-80` (refusals), `:95-103` (holds nothing running), `:117-128` (metrics), `:130-...`
  (status); `rule-firing` `:11-36`, `:57-77`, `:217-233`; `rule-state` `:10-34`, `:88-...` (conflict); `rule-matching`
  `:129-145`, `:146-...` (unreadable once per rule and type); `keyed-dispatch` (`internal/dispatch.KeyedPool`, callers
  `graph/embedding/worker.go:300`, `processor/graph-index/index.go:125`, `processor/graph-ingest/keyed_ingest.go:174`);
  `transport-client` `:25-51` ("Settlement follows the decision"), `:160-175` (late delivery lost on a core
  subscription), `:194-225` (handler contexts); `lifecycle-suite` (no drain or in-flight wording: `grep -n -i -E
  'drain|in.flight|handler'`: 0); `component-lifecycle`; `harness-boundaries` `:1039-1065` (consumer creation).
- **The consumer guard:** `internal/harness/contract/consumerpolicy_test.go:40-43` — `"processor/graph-ingest/
  consume.go": true,` / `"storage/objectstore/component.go":  true,`. The spec text names only graph-ingest
  (`harness-boundaries/spec.md:1041-1042`, "outside `processor/graph-ingest/consume.go`"): the spec lags the guard by
  one file. The pin's rule processor already calls two policy entry points (`processor.go:1123` `GetConsumerConfig`,
  `:1139` `ConsumeStreamWithConfig`), so the split plan's correction (`split.md:72`) is an allowlist entry, not a new
  call.
- Ledger: `docs/admission-ledger.yaml:5314` (`processor/rule`); its notes forward the message path, the seven collectors,
  the unreadable metric and the drain proof to PR 9 (`:5561-5563`), the gate-pass test (`:5541`),
  `payload_projection_test.go:302-428` and the projection integration test (`:5496-5497`), `publishRuleEvent` (`:5507`).
- Accepted commitments: split plan PR 9 corrections (`split.md:72-79`), decision 1 (`design.md:36-41`: "PR 9 counts
  each firing that runs its actions instead; `events_published` keeps counting `publish` actions and `rule_events`
  notifications, and stops counting graph events; the `rule_events` notification stays"). Main's counter has one
  label value, `action_publish` (`processor/rule/metrics.go:13-14`, `:36-41`, `:53`); the pin's `publishRuleEvent`
  counts the notification (`publisher.go:226-229`), on PR 9's carried range. Decision 2 (`:60-66`), "Proofs
  this plan changes" (`:103-106`), merge order "9 and 11 in parallel; 10 after 9 … semboids qualifies after 9"
  (`:89-91`); target shape "a timer is a message" (`target-shape/proposal.md:36-41`: cron and deadline timers arrive as
  messages "the rule processor reads like any other"); PR 7 D2, D5, D8 (§ 15); PR 8 D2, D6(a), D9, D11 and Open
  Questions (§ 15).
- Main ADRs that bind the path: ADR-111 Decisions 3, 4, 6 (`docs/adr/111-durable-execution-primitive.md:92-150`);
  ADR-112 (library claims); ADR-113 (one run context); ADR-108, ADR-109, ADR-095 (shell). See § 8.
- Absent neighbour: `internal/maxdelivery` (a delivery parked after `MaxDeliver` is recorded; ADR-111 D6, `:144-146`) is
  not on main (`ls internal/maxdelivery`: no such directory); #36 (alpha.10) ports it.

## 6. Category 4: who each name is for

Surface the message path touches. New means the pin does not have it.

| Name | Pin readers | Consumer readers | Basis |
| --- | --- | --- | --- |
| Input ports of kind `nats` and `jetstream` in `ports` | `processor.go:1045-1088` | semboids `configs/flock.json` (`zone_events`, nats `boids.zone.events`); semteams' hot-reload test `cmd/semteams/rule_hot_reload_integration_test.go:73` (nats `events.graph.entity.>`, PR 12's) | `rule-processor` delta; config schema |
| `kv-watch` input | skipped here (`:1052-1055`), PR 10's | semteams `configs/flow-bootstrap.json` (`entity_states`) | stays refused until PR 10 (#788 comment 3) |
| `rule_events` output (by port name) | `publisher.go:176-231` | semteams' hot-reload test (`:76-77`, PR 12's); semboids and semteams configs: 0 | decision 1: "the `rule_events` notification stays" |
| The durable consumer's name | P9 | none (operators) | § 11 |
| `semstreams_rule_messages_received_total{subject}`, `evaluations_total{rule_name,result}`, `triggers_total{rule_name,severity}`, `evaluation_duration_seconds{rule_name}`, `errors_total{rule_name,error_type}`, `state_transitions_total{rule_name,transition}`, `action_gate_passes_total{rule_name}` | `metrics.go:91-183` | semteams Grafana `configs/grafana/dashboards/e2e-testing.json:335-336` reads `semstreams_rule_evaluations_total` and `semstreams_rule_triggers_total` (renamed `semengine_` on main either way) | PR 8 D9 moved them here |
| The unreadable-payload metric (new) | — | operators | PR 6 D7; `message_match.go:44` |
| `deps.PayloadRegistry` read by the rule factory (new for this component) | `processor.go:366` (`SetDecoder`) | semboids passes one (`cmd/semboids/main.go:172-200`) | `component/dependencies.go:49` |
| A `policyEntryPointAllowlist` entry (new) | — | — | `harness-boundaries` spec `:1039-1065` |

## 7. Category 5: problem shapes and nearest instances

- **A component consuming JetStream and core NATS inputs, draining on `Stop` before ending its run context, joining
  handlers through `WaitConsumerHandlers`:** `storage/objectstore/component.go:505-537` (`cleanup`), on
  `component.Lifecycle` (`:95`), run context `:362`.
- **Its proving test, a handler held in flight while `Stop` runs:** `storage/objectstore/stop_join_integration_test.go:69`
  (`TestStopJoinsHandlerAfterConnectionLoss`, JetStream and core lanes).
- **Settlement from a decision:** `natsclient.SettleDelivery` (`delivery_settlement.go:278`), with heartbeat
  `ConsumeDeliveryWithHeartbeat` (`:310`), caller `processor/graph-ingest/keyed_ingest.go:228-234`; by hand from a class
  table, `storage/objectstore/write.go:106-145`.
- **One key at a time across lanes:** `internal/dispatch.KeyedPool` (`internal/dispatch/keyed_pool.go:123`), caller
  `processor/graph-ingest/keyed_ingest.go:174`.
- **Per-instance consumer names:** `storage/objectstore/binding.go:26-94`.
- **Decode, validate, then use:** `processor/graph-ingest/ingest.go:34-58` (validates; the pin's rule path does not, P2).
- **A typed failure counter:** `fire.go:345-372` (`action_failures_total{action_type,class}`).
- **Token-wise NATS subject matching:** `internal/flowgraph/flowgraph.go:412` (unexported).

Adoption sweep: every shape above has an existing instance; none is established by this change unless the design
adds one.

## 8. Category 6: the pin's decision records

Searched over the pin's 85 records (`docs/adr/*.md` on the scratch copy): `grep -l -i -E 'message_handler|processor/rule|
rule processor|rule-processor'` (21 hits, PR 8's list plus 040), `grep -l -i -E 'settle|settlement|\bAck\b|redeliver|
MaxDeliver|Term\('` (21), `grep -l -i -E 'rule_events|fire_every_n|total_triggered|extractEntityID|entity_id'` (8).

- **ADR-039** (pin, not in `docs/adr`): `$message.*` substitution (`039-…md:94-98`); the split plan has PR 9 check its
  substitution clause (`split-plan/inventory.md:168`); deny/approve not carried.
- **ADR-111** (main) D3 retry only before the effect, D4 effect then record then acknowledgement, D6 settlement is the
  delivery edge (`:92-150`); a lane that cannot declare idempotency declares at-most-once (`:49-51`). Binding.
- **ADR-113** (main): `Start` creates the one run context, `Stop` ends it; "graph-ingest cancels its run context after
  it drains its consumers" (`113-…md:103-104`). Binding.
- **ADR-112** (main): library claims cite a probe; `WaitConsumerHandlers` is the join, `Closed()` is not
  (`112-…md:223-229`). Binding on § 12.
- **ADR-108, 109, 095** (main): the shell; Health and ErrorCount. Binding through `component.Lifecycle`.
- **ADR-110** (main) D2 and Q1: the save is fenced; PR 8 D6(a). Binding.
- **ADR-094** (main): rule activation is PR 12's; boot-only composition. Kept.
- **ADR-072, 048, 070** (pin): keyed ingest, bounded dispatcher, durable dispatch: govern graph-ingest and agentic
  packages, not this path; named for § 7's shapes only.
- **ADR-076** decisions 1-3, 5 not ported (decision 1); 041, 047, 049, 048 kept by PRs 1, 5, 3, 6, 7. 040, 054, 060, 098:
  name the processor in passing; nothing on this path. 031 (PR 11). 083, 088, 079, 066 (PR 10).

## 9. Open issues against `processor/rule`

Queries (`gh issue list --state open --search "<q>" --limit 200`): `rule`, `processor`, `rule-processor`,
`message_handler`, `"message input"`, `"message path"`, `settlement`, `settle`, `redeliver`, `"JetStream consumer"`,
`fire_every_n_events`, `total_triggered`, `recordError`, `rule_events`, `rulepacks`, `entity_id`, `RULE_STATE`,
`pack_id`, `matchMessage`, `"unreadable payload"`, `keyed-dispatch`, `drain`, `WaitConsumerHandlers`,
`"processor/rule"`. Kept:

- #788 (this PR).
- #811, #813 (claimed by draft #817), #814, #815: § 16. All four are in milestone v0.1.0-alpha.9, measured
  with `gh issue view <n> --json milestone` (the brief said none).
- #789, #790, #791 (PRs 10-12); #703 (PR 14); #714 (PR 13).
- #196 (lifecycleguard adoption; `component.Lifecycle` is the rule's), #195 (natsfixture.Open; integration tests),
  #68 (`sync.Once` registration; PR 8 removed the rule site).
- #704 (closed-loop control decision), #24 (durable-execution epic, ADR-111), #9 (epic).
- #36 (maxdelivery observer, alpha.10): does not name the package; adjacent to settlement (§ 5).
- Name the word, not the package: #803, #84, #284, #665, #776, #60, #484, #300, #775, #683, #576, #659, #486, #485,
  #682, #502, #641, #806, #750, #111, #712, #730, #141, #110, #109, #635, #802, #108, #780, #779, #155, #350, #554,
  #614, #134, #734, #765, #535, #487, #798, #630, #477, #536, #270.

## 10. Shape sweep (pin copy; dispositions are the design's)

1. **A second spelling.**
   - F1 `message_handler.go:394` — `// Simple wildcard matching - in production, use proper NATS subject matching`:
     subject matching beside NATS', wrong for `*`; and with every message rule on `>` (P6), `:399-405` never runs for
     a loaded rule.
   - F2 `message_handler.go:40` — `func shouldFireAction(n int, counter *atomic.Int64) bool {` with `matchCounters`:
     every-N beside `fire.go:173-178`. Superseded by PR 7 D5 (#788 comment 1).
   - F3 `message_handler.go:435` — `if genericPayload, ok := payload.(*message.GenericJSONPayload); ok {`: the key read
     from one concrete payload type, beside `ruleFields`; the pin's comment (`:415-432`) keeps the two apart on purpose.
   - F4 `message_handler.go:85` — `atomic.AddInt64(&rp.messagesEvaluated, 1)` with `errorCount`, `lastActivity`:
     counters beside `component.Lifecycle.CountInput`/`CountError`.
   - F5 `processor.go:1115` — `consumerName := fmt.Sprintf("rule-processor-%s", sanitizedSubject)`: the name ignores the
     pack and instance, so two rule processors on one subject share one durable consumer; and `*`→`all`, `>`→`wildcard`
     (`:1112-1114`) make `a.*` and `a.all` one name.
   - F6 main: `matchMessage` (`message_match.go:24`) beside `recordStep`'s `r.match` (`evaluation.go:95`); the
     unreadable report lives only on the first, which has test callers only.
2. **A copied shell.** F7 `processor.go:1155` — `func (rp *Processor) waitForStream(ctx context.Context, streamName
   string) error {`: the third copy (graph-ingest `consume.go:184`, objectstore `component.go:463`).
3. **A layered interface with one implementation:** none in these ranges (the `Rule` interface and `Subscribe` went
   with PRs 2 and 6; `ledger:5492-5493`).
4. **Exported surface with no reader:** none exported in these ranges. F8 `lifecycle_owner_test.go:124-131` builds a
   `Processor` from private fields with a fake handle (a test-only seam); the split plan does not carry it as written
   (`design.md:103-106`).
5. **Classification by error text.** F9 `message_handler.go:486` — `if strings.Contains(errorMsg, "unmarshal") ||
   strings.Contains(errorMsg, "marshal") {` and `:476` — `parts := strings.Split(errorMsg, "rule ")`. Named required
   by the split plan (`split.md:74-75`, [classification by error text]).

Also found:

- F10 P1 (`processor.go:1141`) with P2, P3, P4: every outcome is acknowledged; a decode failure, an evaluation error
  (a `RULE_STATE` read failure included) and the degraded-guard drop leave only a log line. The split plan names the
  decode case required (`split.md:73-74`, [fail closed]); P3 and P4 are not in the plan.
- F11 `processor.go:1139-1141`: no progress heartbeat, and two 30 s clocks. Past `MessageTimeout` (P10) the handler's
  context ends mid-list and P1 still acknowledges; past `AckWait` (30 s default, `natsclient/stream.go:897`) the server
  may redeliver while the first handler runs (`transport-client` spec `:25-46` names the heartbeat helper that
  prevents it). A panic (P11) is Nak'd and redelivered after a partial effect.
- F12 `processor.go:1298` — `case <-consumers[i].handle.Closed():`: the pin's join is `Closed()`, which natsclient says
  can close while a handler still runs (`natsclient/stream.go:421-427`; ADR-112 `:226-227`).
- F13 `message_handler.go:227-231`: `rulesTriggered` counts only firings whose graph events published (decision 1;
  `split.md:76-77`, [silent degrade]); its readers are gone on main (§ 3).
- F14 `message_handler.go:126-127` — `rp.metrics.triggersTotal.WithLabelValues(ruleName, "info").Inc()`: `severity` is
  always `info`; `messages_received_total{subject}` (`:52`) has one series per received subject, so a wildcard input
  port grows it with the traffic.
- F15 `publisher.go:200-206`: the notification is a bare JSON map, not inside a `message.BaseMessage`, with `"action":
  eventType, // For backward compatibility with tests`; its port is picked by name (`:179`) and must declare one subject
  (`:187-188`).
- F16 `message_handler.go:87-94`: the message cache write (the `message_cache` key, refused by PR 8 D4).
- F17 `message_handler.go:18-34`: `snapshotRules` copies three maps per message for hot reload; main's rules are fixed
  at construction (`processor.go:41`).
- F18 `message_handler.go:67-76`: no `Validate` after decode (graph-ingest validates, `ingest.go:49-52`).
- F19 `message_handler.go:134-137`: only a rule with stateful lists reaches the evaluator; a message-ID key (P5) then
  adds one `RULE_STATE` record per message and rule, which nothing deletes. On main every evaluation that changes
  state saves, a non-matching one included (`evaluation.go:129-130`), so a message-ID key adds a record for every
  message each message rule is evaluated for, matched or not (`RetentionNoLifecycle`, PR 8 D6;
  `DeleteAllForEntity` is per entity, `state_tracker.go:214`).

## 11. Same-class collision table (the rule processor's durable JetStream consumer)

| Dimension | Evidence |
| --- | --- |
| Semantic class | a durable consumer delivering one input port's subject to one component, settled per delivery |
| Owners | pin rule processor (P9); graph-ingest (`consume.go:95-160`); objectstore (`binding.go:26-94`, `component.go:428-457`) |
| Catalogs | none; consumers come from port facts (`component/port_jetstream.go:105-135`), not a catalog |
| Status | graph-ingest records bound consumers for readiness (`consume.go:164-168`); objectstore checks its consumer (`input_check.go:95-101`); the pin's rule processor: none |
| Lifecycle | created at `Start` with `AutoCreate: false` (the stream must exist, P9); drained at `Stop`; the durable stays on the server after `Stop` (no delete in either `cleanup`) |
| Ownership | one durable per name: two processes, or two packs on one subject at the pin (F5), share it and split its messages |
| Readers | the handler; `natsclient` consumer metrics (`stream.go:706-708`) |
| Writers | `natsclient/stream.go` only (guard, § 5) |
| Recovery | redelivery up to `MaxDeliver` (default 3, `port_jetstream.go:126-130`); the parked-delivery observer is not ported (#36) |

## 12. Library behaviour the path rests on (ADR-112: probe or "not promised")

- `Closed()` can close before a handler returns; `WaitConsumerHandlers` returns nil once every handler returned:
  natsclient doc (`stream.go:421-427`; `owned_delivery.go:232`), probe `TestWaitConsumerHandlersAfterConnectionLoss`
  (ADR-112 `:226-229`, measured at v1.54.0; `go.mod` is v1.55.0).
- `Subscription.Drain` returning nil proves every handler returned (`natsclient/client.go:1048-1050`, `:976-990`).
- A core-subscription handler's context ends at a 30-second processing timeout (`client.go:1046-1047`); a JetStream
  port consumer's handler context does too unless `MessageTimeout` or `DisableMessageTimeout` is set (P10,
  `natsclient/stream.go:60-71`, `:667-669`). natsclient code, read; no nats.go timing claim.
- A raw JetStream handler's panic is Nak'd by natsclient (P11, `stream.go:827-845`); natsclient code, read.
- Nak redelivers with a higher delivery count; a heartbeat keeps long work from redelivery (`transport-client` spec
  `:25-51`).
- Whether one consumer's handler runs one delivery at a time: natsclient states nothing (`grep -n -i -E 'one at a
  time|serially|concurrently' natsclient/stream.go natsclient/client.go`: 0): not promised.
- What a scheduled message (target shape) looks like on this input: PR 11's and PR 14's probes, not this path's.

## 13. Message keys, ports and the evaluator's per-key state

- **Port kinds:** `component/port.go:24-35`. The pin's message input accepts `nats` (one subject, may hold wildcards;
  `processor.go:1070-1083`) and `jetstream` (one stream subject, `:1057-1068`, `:1098-1102`); `kv-watch` is PR 10's
  (`:1052-1055`); any other kind fails `Start` (`:1085-1087`). semboids: one `nats` input `boids.zone.events`; semteams'
  configs: one `kv-watch` input and no message input (`configs/flow-bootstrap.json`, `e2e-flow-bootstrap.json`).
- **Which rules a message reaches:** every enabled rule with no `entity.pattern`, for every input (P6).
- **The key (P5):** `entity_id` from a `GenericJSON` payload, else the message ID. semboids' events are `GenericJSON`
  with `entity_id` set to the boid's entity ID (`internal/sim/component.go:646-654`, `:689-697`).
- **What the key decides on main:** the record `<pack>.<rule>.<key>` (`state_tracker.go:127`); the transition, so on
  a message-ID key every match is an entry and nothing exits (`evaluation.go:103-113`); cooldown (`fire.go:170-172`),
  every-N (`:173-178`) and the cap (`fire.go:190`, stored per key) all count per key, so on a message-ID key with N > 1
  nothing fires and cooldown and the cap never hold (#788 comment 1); `ec.EntityID` for lifecycle and triple actions
  and the publish message (§ 4).
- **Revision:** the evaluation skips a revision at or below the saved one (`evaluation.go:79-81`); on the message path
  the pin passes 0 (`message_handler.go:141-142`), so no replay guard runs. A redelivered message (same ID, § 4) whose
  first run saved a match evaluates as a steady match: `while_true`, not `on_enter` (`evaluation.go:109-112`).
- **Concurrency:** evaluations of one key "promise nothing" (PR 7 D2), the save refuses the second
  (`evaluation.go:177-179`); the pin handles each input inline (P7); two inputs, or two replicas on a core subscription
  (no queue group, `processor.go:1076`), can evaluate one key at once.
- **Consumer gate keys:** semboids' seven rules set no `max_iterations`, `cooldown` or `fire_every_n_events` (`grep -c`
  over `configs/rules/zone-steering/*.json`: 0 each), so the default cap of 3 per key binds (PR 7 D6); semteams sets
  `fire_every_n_events` in no rule (one note, `configs/rules/ops/01-run-terminal-observe.json:59`).

## 14. Adopter seam inventory

Who carries it: semboids (the qualifying consumer for this PR, `design.md:91`); any product with message rules; config
and rule authors.

1. What they must know: (a) the key is a `GenericJSON` payload's `entity_id` or else the message ID, and a typed
   payload always keys by message ID (P5); (b) the payload registry must hold the payload types the input carries,
   `core.json.v1` included (`message.RegisterPayloads`, `message/generic_json.go:33`); (c) a JetStream input's stream
   must exist before `Start` (P9), its consumer starts at new messages unless the port says otherwise
   (`port_jetstream.go:108-112`), and it redelivers up to 3 times; (d) every message rule sees every input subject (P6);
   (e) the default cap of 3 per key binds a message rule too; (f) semboids binds runtime controls on every boot
   (`internal/api/controls.go:7-11`, `componentregistry/register.go:59-62`, `cmd/semboids/main.go:407-409`), which
   only PR 12 (#791) satisfies (judge ruling 7272702518); (g) a core NATS input is at-most-once (`transport-client`
   spec `:160-170`); (h) replicas of one pack on a core input each evaluate every message (§ 13).
2. If they do nothing: (a) a typed payload's lifecycle action targets a UUID and fails at fire time, its gates never
   bind, and its records grow one per message (F19); (b) every message fails decode, dropped with a log line at the pin
   (P2); (c) `Start` fails after ~50 s of retries (P9), or messages published before the consumer bound are skipped; (d)
   a rule written for one subject fires on another input's messages whose fields match; (e) semboids' steering stops
   after three firings per boid per rule; (f) boot error "rule-processor does not implement application rule
   control"; (g) messages sent while the processor is down are lost silently; (h) actions run twice; the second save
   is refused (`errs.ErrRevisionMismatch`), loud.
3. Where they find out: (a) nowhere for the gates and the growth; a runtime error for the lifecycle target; (b) log
   line; (c) boot error, or nowhere for skipped messages; (d) nowhere; (e) the cap metric and fact (PR 7 D6); (f) boot
   error; (g) nowhere; (h) runtime error after the doubled effect.
4. What they should have to know: nothing silent. The gap is items (a), (b), (d), (g): four facts at "log" or below,
   more than two, so a design finding.

## 15. What earlier PRs and rulings sent forward

- **#788 comment 1 (PR 7, #810 task 5.4):** "PR 9 settles message keys: make these hold, refuse them at load, or
  declare it"; no every-N gate of its own (supersedes `split.md:77`); a match error is returned and "the caller logs it
  once" (PR 7 D8, `design.md:165`). Facts: § 13.
- **#788 comment 3 (PR 8, #812):** (1) lift PR 8's refusals for `nats` and `jetstream` ports and enabled message rules,
  entity rules stay refused until PR 10 (`config.go:110-118`, `processor.go:125-132`); (2) one run context and the
  consumers; (3) "Settlement should check for that sentinel before `errs.IsInvalid`, and must not redeliver such a
  message" (`errs.ErrRevisionMismatch`, PR 8 D6a); (4) the unreadable-payload metric (§ 3: `matchMessage` premise);
  (5) semteams' PR 4 action tests that need message input; (6) #814; (7) semboids cannot boot at PR 9; (8)
  `rule.action.capped` is declared in `vocabulary` (done, PR 8 D8).
- **Judge ruling 7272585945 (#812 task 1.2):** "PR 9 (#788) owns the first meaningful drain test: hold a real handler
  in flight, start stopping, and prove its work finishes before the run context ends." Nearest instance: § 7.
- **Judge ruling 7272702518 (#812 task 1.1):** "PR 9's design should say that semboids with this binding needs PR 12
  (#791). Earlier use would require semboids to make the binding optional." Measured: § 14 1(f).
- **semteams' action tests (PR 4, via PR 8 D11):** the four files (`test/contract/rule_family_consumer_test.go`,
  `research_loop_budget_test.go`, `cmd/semteams/approvalpause/rule_order_test.go`,
  `test/contract/autoresearch_reply_integration_test.go`) all run rules with an `entity.pattern`
  (`configs/rules/research/01-coordinator-research-spawn.json`, `agent-run/12-…`, `13-…`, `research/*`,
  `autoresearch/*`). Measured: **0** need message input; all need PR 10's entity input. semteams' 36 rules without a
  pattern (`create-change`, `dev-via-test`, `proof-readiness`, `dev-from-task`) are loaded by neither bootstrap config.
- **PR 5:** `rule_integration_test.go:773-930` (`update_kv` end to end) to PR 9 (`rule-core-05/inventory.md:356`).
  Measured: it needs entity input (§ 1), the same reasoning the judge applied to D11.
- **PR 6:** `extractMessageData` reads `ruleFields`; `payload_projection_test.go:302-428` and the integration test;
  "whether message rules see every subject (`>`) as today" (`rule-core-06/inventory.md:308-309`); "PR 9 … revisits the
  message-rule refusal if it gives a message rule an entity" (D6, `design.md:94-95`); how often an evaluation error
  is logged (PRs 7 and 9, `:310`); the unreadable metric (D7).
- **PR 4:** `publishRuleEvent` (`publisher.go:175-231`); "the message path's entity ID, which a triple action with no
  subject writes to" (`rule-core-04/inventory.md:450-451`).
- **PR 3:** "PR 9 the message path's entity key" (`rule-core-03/design.md:119`; D9 `:93`).
- **PR 7:** the gate-pass metric test `fire_every_n_events_test.go:108-182` (`rule-core-07/inventory.md:31`).
- **PR 8:** the seven collectors and the unreadable metric (D9 `:142-143`); the drain proof (D2 `:45-53`, D11); a #811
  fix and PR 9 both touch docs, "whichever merges second merges `origin/main`" (`:183-184`).
- **Split plan:** the six PR 9 corrections (`split.md:72-79`; § 3 and § 10 measure each); `Stop` drains the consumers
  before the run context ends, proved through `Start` and `Stop` (`split.md:69-71`, `design.md:103-106`).

## 16. Follow-ups #811, #813, #814, #815 (none taken into scope)

Ruled after this inventory: the scope judge placed all four in alpha.9 and said "settle #814 before or with PR 9"
(#9 comment 7280983629). The design takes #814 (D11) and leaves #815 to its own change.

- **#811** (`$state.` condition loads and never matches) and **#813** (`$entity.lifecycle.` condition with no manager):
  both are `Load` changes (`load.go`), placed by PR 8's inventory § 15 in "its own quick change, landed before PR 9 or
  with it", and now claimed by draft #817 (Closes #811, #813). PR 9's code does not edit their seam; their harm becomes
  reachable once PR 9 admits enabled message rules (#813: only if a message rule reads `$entity.lifecycle.*`, which
  PR 6 D6 refuses in a rule with no pattern, so #813's trigger on PR 9's path is none; #811's is any message rule with
  a `$state.` condition: 0 of 91 consumer rules, PR 8 § 15). Binding basis for PR 9 to take them: none found; the
  design states the merge order with #817 (shared `docs/configuration.md`).
- **#814** (publish to a wildcard jetstream port goes out unacknowledged): the code is PR 8's (`publisher.go:56`); the
  behaviour has a doc line only (`docs/configuration.md:77-80`). A declared degrade is a log line, a metric and a test
  that observes them (`.agents/contracts/semengine-developer.md:197-201`; reviewer contract `:545`), so that rule is
  unmet. Its first trigger is PR 9's
  first enabled rule with a `publish` to such a port. Named consumers at PR 9: none (semboids' output is `nats`;
  semteams' `agent.task.*` jetstream port is used by entity rules, PR 10, and by `publish_agent`, a family). With no named
  real-world trigger, #185 (reviewer contract `:543-547`) makes it `MEDIUM` at most and not required work, unless the
  design names a trigger. Open for the design or owner: whether the PR 8 forward on #788 ("Fix or declare it before
  rules fire") is an accepted design commitment that binds regardless.
- **#815** (duplicate `pack_id` refused only via `ConfigureRulePackMutations`): the seam is `service`
  (`service/rule_pack_bind.go:123`), not this package. PR 9 makes a new effect reachable: two processors on one pack
  and one input both evaluate a message, run its actions, and the second save is refused (§ 13). Candidate basis:
  integrity (records shared across packs are PR 8's, already on main); the trigger is an operator misconfiguration.
  The design rules whether it stays.

## 17. Intent check

No capability boundary moves. Message input belongs to the rule engine, admitted (Q15; PR 8 § 13); the graph-event
path is dropped by owner ruling (#9 comment 7160955176). Port kinds beyond `nats` and `jetstream` stay refused, entity
input is PR 10's (approved split, `split.md:20`).

## 18. Brief hypotheses checked

- "#811, #813, #814, #815 are in no milestone": all four are in v0.1.0-alpha.9.
- "semteams' PR 4 action tests that need message input": 0 (§ 15).
- "`rule_integration_test.go:773-930` is PR 9's" (PR 5): needs entity input (§ 1).
- "PR 9 is the first caller of `matchMessage`": true only if the message path calls it; the evaluation does not (§ 3).
- "The JetStream consumer must move to natsclient's policy entry point": the pin already calls it; what is missing is
  the allowlist entry, and the spec text lags the guard (§ 5).
- "`total_triggered`": no reader left on main (§ 3).
- "`vocabulary/rulepacks` must be replaced": no main package; its one pin reader in these files is the entity-input
  test (§ 3).
