# Inventory: rule-core-10-entity-input

base: `6019fb9133965a8bd17eefe982fc5a1a43e5eadc` (empty claim commit on `claude/rule-core-10-entity-input`, on
origin/main `49b5472e`; draft PR #824). Pin copy: `git archive 8b99efe9` of SemStreams, unpacked to a scratch
directory (local only). Consumers, files only: semteams `c8571b341085c120bedd6b0a17e8ee2dfa8edfcc`, semboids
`37dbdb088438a2601c8556d012ab2c33bec85da2`. Architect: claude (claude-opus-5-5).

**Question.** What does PR 10 carry? The split plan says "`ENTITY_STATES` watch, bootstrap, generation, debounce,
readiness; the entity message as a registered payload" (`archive/2026-11-25-design-rule-core-split-plan/split.md:20`).
It is held against:

- the binding PR 10 corrections (`split.md:80-86`);
- owner decisions 1 and 2 (`design.md:25-66`);
- the forwards from PRs 7, 8 and 9 on #789 (three comments);
- PR 7's design (`archive/2026-11-30-rule-core-07-evaluator/design.md:33-65`).

**Track:** `design`. The change edits the `rule-processor` requirement "Only what an input can feed is accepted"
(`openspec/specs/rule-processor/spec.md:123-147`) and reaches readiness and follower capabilities.

**Lifecycle owner:** `Processor`, from PR 8. No new owner, unless the entity watch is given one (design D1).

## 1. Size (measured at the pin, `wc -l` / `sed -n a,bp`)

| Production (pin) | Range | Lines | Notes |
| --- | --- | --- | --- |
| `entity_watcher.go` | whole | 1,075 | `UpdateWatchBuckets` / `updateWatchBucketsWithFactory` / prepared-watcher rollback `:296-441` (~146) has no production caller outside `runtime_config.go:91` (PR 12) |
| `readiness.go` | whole | 229 | does not compile on main (§3) |
| `entity_evaluation_fence.go` | whole | 227 | sent from PR 7 (`rule-core-07/inventory.md:24`) |
| `message_handler.go` | `:235-386` | ~152 | `evaluateRulesForEntityState` `:246-362`, `entityStateToMinimalMessage` `:368-386`; `hasStatefulRuleActions` `:364-366` was taken by PR 9 |
| `processor.go` | fields `:121-179`; Start `:929-950`; Health `:499-515`; cleanup steps 4-6 `:1287-1320`; `fenceAndSnapshotEntityWatchers`/`awaitEntityBorrowSettlement` `:1351-1395`; own-write tracker `:1557-1683` | ~350 | PR 8 forwarded `:1570-1683` (114) |
| `config.go` / `factory.go` / `schema.go` | `config.go:38-56`, `:197-219`, debounce codec halves; `factory.go:71-91`; `schema.go:31-51` | ~102 | PR 8 refuses the four keys until PR 10 (`rule-core-08/design.md:70-74`) |
| `metrics.go` | `debounceDelaysTotal`, `stateTransitionsTotal` and the entity evaluation collectors | ~15 | |
| `owner_lane.go` | whole | 167 | only if `UpdateWatchBuckets` lands here (`rule-core-07/design.md:36-39`) |
| **total** | | **~2,150** (+167 lane) | |

| Test (pin) | Lines | Range carried | Drops / moves |
| --- | --- | --- | --- |
| split row 10 (10 files) | 3,684 | `entity_rule_pattern_selection` 560, `entity_state_identity` 233, `atomic_bootstrap` 458, `debounce_integration` 514, `debounce_test` 221, `generation` 345, `hardening_integration` 156, `watcher_integration` 580, `readiness_integration` 236, `readiness_test` 381 | `entity_watcher_debounce_test.go` tests `CoalescingSet` itself, already covered at `internal/cache/coalescing_set_test.go:23-`, `coalescing_set_prop_test.go:45`, `background_test.go:64-129`. `entity_state_identity_test.go:123-233` tests message keys (`extractEntityID`), PR 9's surface (`message_path.go:68` `messageKey`). `generation_test` (345) tests `UpdateWatchBuckets` (PR 12's caller) |
| `entity_evaluation_fence_test.go` | 139 | whole | `:13-56` tests `awaitEntityBorrowSettlement` |
| `revision_tracking_test.go` | 163 | whole | own-write tracker |
| `state_cleanup_integration_test.go` | 95 | whole | delete → `DeleteAllForEntity` |
| `lifecycle_runtime_test.go` | 94 | `:30-96`, `:244-270` | `:97-213` goes with the owner lane |
| `processor_debug_test.go` | 283 | `:44-309` | asserts `DebouncedCount`, `PendingEvaluations`, `TrackedRevisions`, which main's `debugStatus` does not have (`processor/rule/processor.go:99-103`, two fields) |
| startup-wait, `config_test`, `graph_state_contract`, `reader_capabilities` | 468 | whole | `graph_state_contract_test.go:9-45` asserts the global latch (§2 F3) |
| `schema_test.go` | 23 | `:60-82` | |
| `rule_integration_test.go` | 496 | `:71-221` KVEntityStateWatch, `:504-659` DynamicWatchPatterns, `:772-964` TransitionOperator_UpdateKV | `:504-659` needs `UpdateWatchBuckets` (PR 12) |
| **total** | **~5,445** | | |

Consumer tests forwarded to be re-proved as processor tests on NATS (they are consumer files, not pin lines): semteams
`test/contract/rule_family_consumer_test.go` (301), `research_loop_budget_test.go` (555; `:471-503` builds
`rule.NewStateTracker` and `NewStatefulEvaluator`, both gone on main), `cmd/semteams/approvalpause/rule_order_test.go`
(279), `test/contract/autoresearch_reply_integration_test.go` (429).

Docs: `processor/rule/docs/entity-watching.md` (478 lines) and the rule half of `entity-or-bucket` (`split.md:108`;
SemEngine's copy defers it at `.agents/skills/entity-or-bucket/SKILL.md:64-65`).

Carried pin lines: ~2,150 + ~5,445 = **~7,600**, against a guide of 3,000.

## 2. Shape sweep (pin copy; disposition basis per protocol "Bounded port scope")

| # | Finding (pin `path:line` — text) | Shape | Disposition (basis) |
| --- | --- | --- | --- |
| F1 | `config.go:41` — `EntityWatchBuckets map[string][]string` (tag `json:"entity_watch_buckets"`); `config.go:225` — `Name: "entity_states", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}`; `processor.go:1052-1055` — `case component.PortKindKVWatch: // Entity state watches are owned by the dedicated watcher lifecycle ... continue` | second spelling of one fact (which entities feed the processor): the processor key, a kv-watch port that is parsed and never read, and each rule's `entity.pattern` (`definition.go:78` on main) | **required** that one fact drives the watch and that no declaration is accepted and ignored [surface audit (b); "ported components refuse unknown config keys" (AGENTS §1)]. Which spelling survives is a design question. semteams pays for the duplication today: `test/contract/predicate_contract_test.go:600-625` cross-checks watch patterns against rule patterns |
| F2 | `entity_watcher.go:99-133` (own startup wait over `OpenCatalogReader`), `:186-214` (own bootstrap progress), `readiness.go:109-202` (own heartbeat, `EnsureBucket`, publisher), `:207-228` (own gauges) | copied shell of `graph/follower` (main `graph/follower/follower.go:1-24`, `:155-219`, `:246-279`, `:337-373`) | rewrite **required** [build: §3 rows 5-8 do not compile]. Adopting the follower is optional: ADR-108 D4/D5 bind "a graph processor ... if it projects `ENTITY_STATES`" (`docs/adr/108-processor-shell.md:83-84`) and do not name the rule processor; ADR-108 calls `pkg/lifecycle`'s pattern watch "a workflow reader, not a projection" (`:162-164`) |
| F3 | `entity_watcher.go:1018-1034` — `markGraphStateResetRequired ... latches rule evaluation off until the process is restarted`; `processor.go:121-128`; `entity_watcher.go:57-64` `markGraphStateGuardDegraded` | global kill switch on one damaged value | **required** correction [ADR-108 amendment 2026-11-19 (`108-processor-shell.md:13-21`); ADR-109 amendment (`109-ready-after-boot.md:5-11`, `:100-106`): "one damaged stored value no longer stops a component"; #657 ruling 3, #658]. Basis for the per-key record: `graph/follower/damaged.go:18-60` |
| F4 | `message_handler.go:369-386` — `payload := message.NewGenericJSON(payloadData)` with `"timestamp": time.Now()`, `"version": entityState.Version` | `GenericJSON` built from known fields (`semengine-architect.md:129-131` names this exact site) | **required** [#9 ruling; ADR-110 `110-write-seam.md:110`; build: `graph.EntityState` has no `Version`, `graph/types.go:23-43`]. **Premise check:** the message's only reader is `ruleInstance.ExecuteEvents(messages)` (`message_handler.go:206`, inside `fireRuleActions` `:176-232`). That is the graph-event path owner decision 1 dropped (`design.md:25-48`). `publishRuleEvent` (`publisher.go:175-231`) does not read it. Searches: `grep -rn 'entityStateToMinimalMessage\|"kv-watch"'` over the pin's production code gives only `message_handler.go:355-385`; no `entity.state.v1` type exists on main (`git grep 'entity\.state'`: 0). The split plan's "moves to a registered payload" therefore has no reader after decision 1 |
| F5 | `processor.go:145-147` — `// statusInterval is a TEST SEAM only`; `:173-175` `entityWatcherPrepare`, `entityBeforeDispatch`, `entityBeforeEvalLock`; `entity_evaluation_fence.go:31-35` — `// Test seams are zero in production`; `entity_watcher.go:443-445` `handleEntityUpdates` ("unmanaged test/legacy", `:500`, `:995-1003` `work.legacy`); `:870-876` `evaluateEntitiesInBatchWithFetcher` | unexported test-only code in production | **required** not to carry as back doors [AGENTS §4 "no back door ... unexported test-only pin code follows Bounded port scope"]. The tests that use them are rewritten through production seams |
| F6 | `entity_watcher.go:301` — `func (rp *Processor) UpdateWatchBuckets(newBuckets map[string][]string) error` | exported, no production reader at the pin (`grep -rn UpdateWatchBuckets` → only `runtime_config.go:91`, which calls the unexported `updateWatchBucketsWithFactory`; semteams and semboids: 0) | drop or defer to PR 12 [surface audit (a)]. Generation (`:186-214`) exists only because the watcher set changes at runtime (`:197-206`); with a static set there is one generation |
| F7 | `docs/entity-watching.md:40-47` — "pattern-specific evaluation is disabled; the authoritative `ENTITY_STATES` guard remains active" against `entity_watcher.go:22-28` "There is no dedicated ENTITY_STATES contract-guard watcher" | behaviour a doc describes that no code implements | **required** in the carried doc [surface audit (c)] |
| F8 | `readiness.go:207-228` — `readinessGaugesOnce sync.Once ... readiness.NewGauges(readiness.ProducerNames{...})` | package-level singleton registration | **required** [metric-registry rule; #68 class; build: main's `readiness.NewGauges(subsystem string)` with `Register` returning an error (`graph/readiness/gauges.go:41`, `:103`)] |
| F9 | `processor.go:934-936` — `if err := rp.watchEntityStates(runCtx); err != nil { rp.logger.Warn(...) }`; `:945-946` publisher failure Warn | Start succeeds with entity input dead (latched degraded) | fail-closed basis (AGENTS §1 "any skip, drop, or degrade is declared"). It is declared (latch, Warn, Health), so required only if the design rules that Start fails |
| F10 | `entity_watcher.go:502`, `:528-538`, `:548-566` (`bootstrap` true for every pre-marker entry) with `entity_evaluation_fence.go:211-215` — `if snapshot.Revision > 0 { return snapshot.Revision > e.latestRevision }` | the bootstrap flag is not limited to one admission per key and pass | **required** [PR 7 judge rulings #810 comments 7267068010 and 7267134278, forwarded on #789: "admit at most one bootstrap snapshot per entity key and pass"]. A key written during the replay can be delivered twice before the marker; at the pin both deliveries carry `bootstrap=true`. Whether nats.go v1.55.0 does this is unprobed (§6) |
| F11 | `entity_watcher.go:706-728` — `encodeEntityWatchPendingKey ... entityID + "\x00" + key + "\x00" + generation` | a struct encoded in a string to fit `CoalescingSet`'s `[]string` | optional; disappears with F6 |
| F12 | `metrics.go:173` "Coalesced updates due to debouncing" against `entity_watcher.go:915-918` (adds the entities evaluated per batch) | the metric counts something else than its help text says | optional |
| F13 | `processor.go:1574-1580` — `defaultRevisionTTL = 5 * time.Minute`; `:1666-1683` sweeper goroutine | in-memory own-write skip pruned by wall clock | design question; main's writer discards the revision (§3) |
| — | classification by error text: none (`grep strings.Contains\|err.Error()` in the carried files: only `entity_watcher.go:720`, a separator check). Context retention: none (`managedEntityWatcher` keeps `cancel` only, `:186-195`). `context.Background\|TODO`: 0 | | |

## 3. Main's API against the pin's calls (re-measured on main at base)

| Pin use | Main today |
| --- | --- |
| `gtypes.OpenCatalogReader` (`entity_watcher.go:113`, `:127`, `:1051`) | `kvcatalog.OpenCatalogReader` (`graph/kvcatalog/kvcatalog.go:293`), "NEVER creates" (`:286-292`) |
| `gtypes.UnmarshalEntityState(data, &s)` (`entity_watcher.go:767`, `:1065`) | `graph.UnmarshalEntityState(key, data, &entity)` (`graph/entity_predicate_contract.go:288`) |
| `graph.IndexStateResetRequired` (`readiness.go:83`) | gone; `building`/`ready`/`degraded` (`graph/index_status.go:144-146`); the code is `graph.ErrorCodeGraphStateResetRequired` (`graph/state_contract.go:14`) |
| `readiness.EnsureBucket` (`readiness.go:191`), `readiness.BucketGraphStatus` (`:183`, `:197`) | `kvcatalog.EnsureCatalogBucket(ctx, client, graph.BucketGraphStatus)` (`graph/constants.go:73`; the follower does this at `follower.go:193`) |
| `readiness.NewPublisher` one result (`readiness.go:199`) | `(*Publisher, error)` (`graph/readiness/publisher.go:41`) |
| `readiness.ProducerNames` (`readiness.go:224`) | gone; `NewGauges(subsystem string)`, `NewRevisionGauges` (`gauges.go:41`, `:81`) |
| `readiness.KeyRule` | still `"rule"` (`graph/readiness/watcher.go:65-67`); one key for every pack |
| `cache.NewCoalescingSet` one result (`processor.go:930`); `.Close` (`entity_watcher.go:980`) | `(*CoalescingSet, error)` (`internal/cache/coalescing_set.go:74`); `Shutdown(ctx)` (`:195`); `Drain` (`:179`) |
| `entityState.Version` (`message_handler.go:380`) | dropped (`graph/types.go:23-43`; `docs/adr/110-write-seam.md:110`) |
| `resource.NewWatcher` / `DefaultConfig` (`entity_watcher.go:104-120`) | `internal/resource/watcher.go:66`; the follower wraps it (`follower.go:172-181`) |
| `EntityStateEvaluator.EvaluateEntityState` (`message_handler.go:302-308`), `statefulEvaluator.Evaluate` (`:329`) | gone. PR 7's `actionExecutor.evaluate(ctx, states, r, evaluation{entity: ...})` (`evaluation.go:185`, field `:23-24`); rule selection by `semtypes.MatchEntityIDPattern` (`pkg/types/entity_id.go:169`, as `matches.go:65`) |
| `shouldSkipRule` / `trackRuleRevision` fed by `triple_mutator.go:54-55`, `:87-88`, `actions.go:1424` | main's writer drops the revision: `_, err = w.mutations.Reconcile(...)` (`triple_writer.go:130-133`); the rule-ID parameter is `_` (`:57`, `:99`). No tracker exists (`git grep trackRuleRevision`: 0) |
| `rp.stateTracker.DeleteAllForEntity` (`entity_watcher.go:857`) | `StateTracker.DeleteAllForEntity` (`state_tracker.go:224-242`); its filter is `packID+".*."+entityID` (`:234`) |

Test-side compile drift: every carried test builds `NewProcessor(nil, &cfg)` or `mustTestConfig` (e.g.
`graph_state_contract_test.go:13-15`), which main does not have (main builds through `Register` → `newFactory`,
`register.go:34-97`). The tests use `natsclient.NewTestClient`. Main uses natsfixture (AGENTS §3). They read private
latches (`graphStateResetRequired`, `messagesEvaluated`, `rulesTriggered`). Every test is rewritten; none ports as
written.

## 4. What PR 9 built on main that PR 10 reuses

| Piece | Main | Where the entity path plugs in |
| --- | --- | --- |
| One run context | `processor.go:342` — `runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))`, cancel kept in `runState` (`delivery.go:47-73`, `:75-89`) | the entity watch runs under it (or a child that drain ends first, as graph-index does, `processor/graph-index/component.go:270-276`) |
| Keyed lanes | `dispatch.KeyedPool` with 8 lanes and queue depth 64 (`delivery.go:23-26`, `:75-89`); `evaluate` → `SubmitBlocking(ctx, laneKey(in), job)` (`:168-177`); `laneKey` is the entity ID or the message ID (`:200-205`) | entity evaluations submit on the entity ID, the same key space as keyed messages, so one key is evaluated one at a time across both paths. `evaluation.go:181-183` requires this |
| Evaluation per rule | `evaluateRule` (panic recovery, `attempted`) `message_path.go:121-150`; `actionExecutor.evaluate` (read, step, bounded save) `evaluation.go:185-208`; `recordStep` replay guard and bootstrap recovery `:76-85` | the entity job calls these with `entity`, `revision`, `bootstrap` set; `transitionFieldValues(ev.entity)` and the lifecycle lookup are already entity-aware (`evaluation.go:93-97`, `:126`, `:230-257`) |
| `fire_every_n_events` | applied in `fire` per rule and key; `MatchCount` lives in the record (`fire.go:117-129` gates; `state_tracker.go:71`) | nothing to add (§11) |
| Firings and notification | `announceFirings` (`message_path.go:153`); `firings_total{pack_id,rule_id}` (`metrics.go:72-74`) | reusable; its input is the inbound message, so it needs a generalised input |
| Settlement | `decide(outcomes, lastDelivery)` (`settle.go:66`); reasons `settle.go:14-42`; `transientRetryDelay` 5 s (`input.go:31`) | a KV watch has no ack. Entity outcomes need their own disposition |
| Halt | `haltIntake` stops every consumer and sets Health degraded (`delivery.go:146-166`); `runJob` starts nothing once halted (`:181-188`) | per the PR 9 forward, the entity watch joins the halt (stops or cancels its watch) rather than adding a second shape |
| Drain | `drain`: consumers `Drain`, subscriptions `Drain(ctx)`, `WaitConsumerHandlers`, helpers, `pool.Shutdown(ctx)`, then `cancel()`; a ctx ending first keeps everything (`delivery.go:254-294`); called from `cleanup` (`processor.go:373-388`) | the entity watch must stop and its in-flight submits join before `pool.Shutdown` |
| Health | `p.lifecycle.Health(run.haltReason())` (`processor.go:253-258`) | entity stuck states (damaged entities, lost feed) need a reason here |
| Refusals to lift | kv-watch: `messageInput` (`config.go:167-171`, "reads messages from nats and jetstream inputs only"); entity rule: `fedRules` (`processor.go:175-196`, cause `:184`); spec `rule-processor/spec.md:123-147` ("no entity input feeds it") | |
| Lifecycle suite | `TestRuleProcessorLifecycleSuite`, `...WithInputs` (`processor_integration_test.go:134-145`, `:412-430`), `Observe` → `held(o.p)` (`:100-101`) | extend `Observe` to list the watch |

## 5. Connection ownership, readiness, boot (main and pin)

| Question | Pin | Main |
| --- | --- | --- |
| Whose connection carries the watch | `rp.natsClient`, the deps client (`entity_watcher.go:113`) | `p.client = deps.NATSClient`, "the component manager owns it" (`processor.go:57-59`, `:164-165`). The follower uses `cfg.Client`; graph-index passes its deps client (`processor/graph-index/component.go:244-246`). No per-watch connection exists on main |
| Boot cost of another whole-bucket reader | — | `docs/boot.md:61-71`: every whole-bucket reader replays over the one connection; "Revisit the number when a release adds a whole-bucket reader". semteams watches `c360.*.*.*.*.*` (`semteams configs/flow-bootstrap.json:274-278`), which is close to the whole bucket. With values, #750 (nats.go's 64 MiB per-subscription limit) applies; graph-index avoids it with `KeysOnly` (`component.go:250-253`, `follower.go:97-101`) |
| Watch kind | one `bucket.Watch(ctx, pattern)` per configured pattern, with values, not `UpdatesOnly` (`entity_watcher.go:224`, `:199-200`) | the follower holds one `WatchAll` (`follower.go:251`; ADR-108 D4 `:119-121` "one `WatchAll` watcher") |
| Opening a watch safely | under the run ctx | #806 lists the follower site (`follower.go:251`) for `kvwatch.Open` (`internal/kvwatch/kvwatch.go` `Open`) |
| Startup wait | `startup_attempts`, `startup_interval_ms`, defaults 30 × 500 ms (`config.go:43-51`, `:197-219`) | the same keys on every follower adopter (`processor/graph-index/config.go:26-27`, graph-embedding `:41-42`, graph-lexical `:39-40`, graph-clustering `:58-59`); `follower.Config.StartupAttempts/Interval` (`follower.go:80-82`); absent bucket → transient Open error (`:178-181`) |
| Readiness key | `GRAPH_STATUS`/`rule` (`readiness.go:199`); `ready` once every generation's marker has arrived; scope = replayed count; no revision gauges (`readiness.go:48-106`, `:213-216`) | `KeyRule = "rule"` exists (`watcher.go:65-67`) with **no reader** in this repo (`git grep KeyRule`: the declaration only; #635: the readiness `Watcher` has no reader). Pin readers: `test/e2e/scenarios/stages/entities.go:61` (a test). semteams: none (`grep KeyRule\|GRAPH_STATUS` in `.go`: only a port-manifest note that GRAPH_STATUS was dropped) |
| Two packs, one key | one key `rule` for every pack | still one key, and the follower derives the gauge subsystem from the key (`follower.go:201`). Two packs in one process overwrite each other's envelope; `metric.RegisterOrGet` returns the first pack's gauges. Multiple packs are supported (#815 refuses only duplicates, `d212799c`) |
| Envelope semantics | `building`/`ready`; latches outrank (`readiness.go:77-106`) | follower: watermark, `bootstrap_complete` at the snapshot target, damaged record, degraded after 30 s with no completion (`follower.go:104-109`, `:266-275`, `:477-545`); ADR-109 D2: Health from named stuck states, a damaged entity clears with no restart (`109-ready-after-boot.md:100-106`) |
| `deps.Platform` | rule's platform for minting (pin `processor.go:49`) | the entity path mints nothing; `docs/boot.md:154-156`, `:260` unaffected |

## 6. Pin probe and library behaviour

Runs on the pin copy, Go 1.26.4. The pin's `go.mod` pins nats.go v1.52.0 and nats-server v2.12.4; main pins v1.55.0 /
v2.15.3. Pin results therefore do not promise main's versions.

| Run | Result |
| --- | --- |
| `go test -count=1 -race -run 'Entity\|Readiness\|Revision\|Debounce\|Coalesc\|Watcher\|Bootstrap\|Fence\|GraphState\|StartupWait\|DebugStatus\|ManagedWatcher\|ReadinessCompletion' ./processor/rule/` | ok, 126 tests passed |
| same, `-count=5 -cpu=1 -shuffle=on` | ok |
| `-tags integration`: `TestIntegration_EmptyPatternStillDeliversTheNilSentinel`, `..._EmptyReplayIsAuthoritativelyNothingToDo`, `..._NonEmptyReplayReportsScope`, `TestEntityWatcher_DeletedEntityCleansRuleState`, `TestEntityWatcherHardeningRealNATS` | PASS (Docker 29.9.3) |
| `-tags integration`: 8 × `TestIntegration_Processor_Debounce*`, `TestEntityWatcher_RuleTriggerDebouncing`, `_BoundedEvaluations`, `TestIntegration_RuleStopAfterAcceptedStartParentCancellation`, `_KVEntityStateWatch`, `_DynamicWatchPatterns`, `_TransitionOperator_UpdateKV` | PASS |
| Lifecycle suite on the pin's processor | not run: the pin has no `lifecycletest` adapter for `processor/rule`. Main runs it at `processor_integration_test.go:134` |
| Lines the test-text rules reject | §10 |

How the pin behaves, each with its proof:

- **Bootstrap.** Values arrive, then a nil marker, then live updates. The marker arrives on an empty pattern
  (`readiness_integration_test.go:34`, PASS at v1.52.0). Entries before the marker are dispatched with
  `bootstrap=true` and bypass the debounce (`entity_watcher.go:812`). There is no once-per-key admission (F10).
- **Generation.** One per watcher record, bumped on each registration (`:233-256`); readiness is the AND of the current
  generations (`readiness.go:48-75`).
- **Debounce.** 0 means each live entry is evaluated on the watcher goroutine. Above 0, entries go into
  `CoalescingSet` and the batch re-reads current state with `bootstrap=false` (`entity_watcher.go:878-962`,
  `:1050-1075`). A missing key reads as a revision-0 `DELETED` (`:1060-1061`).
- **Delete.** The fence admits it (one revision-0 delete per entity, `entity_evaluation_fence.go:211-227`), pending
  coalesced work is removed, the rules are evaluated, then `DeleteAllForEntity` runs (`entity_watcher.go:784-801`,
  `:849-864`). Proof: `state_cleanup_integration_test.go:25`, PASS.
- **Own-write skip.** Per rule and entity, one use, pruned after 5 min (`processor.go:1557-1683`,
  `message_handler.go:284`). Proof: `revision_tracking_test.go`, PASS (unit).
- **Library statements needing a probe at main's v1.55.0, or "not promised" (ADR-112):**
  (a) a pattern watch with no matching key still delivers the marker. Main has no probe of this;
  `follower_integration_test.go:498-565` covers `WatchAll`.
  (b) a key is delivered once before the marker. No probe anywhere; PR 7 says "not promised"
  (`rule-core-07/design.md:53`).
  (c) the order of keys within a watch. The follower already says it is not promised (`follower.go:59-61`).
  (d) a lost feed on bucket delete or reconnect: about 20 s, measured, not promised (`follower.go:21-23`).
- **Overlap.** The open PR #761 bumps nats.go to v1.56.0. A probe in PR 10 must run at whatever version main pins when
  PR 10 merges.

## 7. Open issues and PRs

Queries run: `gh issue list --state open --search` with `rule`, `coalescing`, `kvcatalog`, `readiness`, `follower`,
`entity_watch`, `debounce`, `bootstrap`, `ENTITY_STATES`. Hits were read; comments were grepped for `processor/rule`,
rule processor, coalescing and `KeyRule`.

| Issue | Names | Recommendation |
| --- | --- | --- |
| #789 | this unit | **retire** (`Closes #789`) |
| #109 | follower and shell adoption ("adopted by the four followers") | stays. It is the graph-* refactor; rule is not on its list. Comment the rule site if the design adopts the follower |
| #110 | readiness envelope refactor | stays (legacy trio, fusion copy) |
| #635 | readiness `Watcher` has no reader | stays; PR 10 publishes and does not read |
| #806 | KV watches through `kvwatch.Open` | stays. PR 10 opens through `kvwatch.Open` if it opens its own watch, or inherits `follower.go:251` |
| #750 | follower slow consumer with values | stays; the design decides whether the rule watch carries values |
| #821 | key listing can omit a key overwritten mid-listing; names `processor/rule/state_tracker.go:137` (now `DeleteAllForEntity` `:234`) | stays. PR 10 is the first production caller of `DeleteAllForEntity`; keyed lanes serialise one process, other replicas do not |
| #704 | closed-loop control of rule loops | stays (the own-write question touches feedback) |
| #68 | `sync.Once` registration workarounds | stays; comment the site `readiness.go:207-219`, not carried (F8) |
| #196 | lifecycleguard adoption | stays; no new site |
| #554, #502 | own-deadline awaits in tests | stay; the carried tests are rewritten (§10) |
| #790, #791 | PR 11, PR 12 | ordering: the owner lane lands with the first of PRs 10-12 that has a submitter (`rule-core-07/design.md:36-39`) |
| #24, #9 | epics | stay |
| #813 | closed by #817 (`7a36f132`); #815 merged (`d212799c`) | — |

Name the word, not the package: #820 (service docs), #823, #730, #602, #775, #765, #108, #734, #781, #141, #712, #110
already listed.

Open PRs (`gh pr list --state open`): #824 (this claim, draft, 0 files); Dependabot #760-#764, of which **#761** (nats.go
v1.55→v1.56) overlaps the probe version. No capability overlap.

## 8. ADRs

| ADR | In `docs/adr`? | Decides for this code | PR 10 must honour |
| --- | --- | --- | --- |
| 066 Honest readiness | yes | envelope; completion-based watermark | envelope fields as main computes them |
| 068 Retention and GC | **no** | a reader never creates `ENTITY_STATES` (D1; pin `entity_watcher.go:80-98`) | met by `OpenCatalogReader`. Port it, or say why not |
| 079 Per-entity poison | **no** | per-entity response (D2, D3; cited by ADR-108 `:123-124`, ADR-109 `:102`) | per-key damage, not a global latch (F3). Port it, or rest on ADR-108/109 |
| 083 Readiness as distributed state | yes | the rule's `GRAPH_STATUS` key | key per producer |
| 088 Per producer | yes | D1 per producer; **D5 rule bootstrap per watcher generation** (`088-…md:77-82`) | generation matters only with a runtime-mutable set (F6). If PR 10 defers it, the ADR-088 D5 change needs owner sign-off |
| 108 Shell + follower | yes | D4/D5 for `processor/graph-*`; amended: no reset latch | binding for "a graph processor that projects"; rule is unnamed |
| 109 Ready after boot | yes | a worker publishes its startup flag; Health from named stuck states; rule named as a worker (`:31-37`, `:52`) | Health stuck states; damaged clears in process |
| 110 Write seam | yes | no `Version` (`:110`) | F4 |
| 111 Durable execution | yes (amended 2026-11-30) | `RULE_STATE` records; transient retry only typed (D3) | entity-path retry |
| 112 natsclient contract | yes | library statements probed or "not promised" | §6 |
| 113 Start context | yes | one run context | Start/run split |
| 094 Boot-only composition | yes (rule parts not ported) | rule activation; `UpdateWatchBuckets` sits with hot reload | defer to PR 12 is consistent |

Searches: `grep -n -i 'rule\|bootstrap'` over 066, 083, 084, 088, 109-113, 094. ADR-068/079 at the pin were not
re-fetched this session; the cites come from the split plan inventory (`split-plan/inventory.md:178`) and ADR-108/109.

## 9. Consumers (symbol and config level)

| Consumer | What it sets | What it needs from PR 10 |
| --- | --- | --- |
| semteams | `entity_watch_buckets: {ENTITY_STATES: ["c360.*.*.*.*.*"]}` and a kv-watch input `entity_states` (`configs/flow-bootstrap.json:274-287`; also `e2e-flow-bootstrap.json:239-249`); 50 rule files with `entity.pattern`, mainly `*.*.agentic-loop.agent.execution.*` (35) and `*.*.chain.agent.execution.*` (13); `rule.Register` (`internal/runtimecatalog/components.go:36`); contract tests pin the key (`test/contract/flow_bootstrap_test.go:149-173`, `predicate_contract_test.go:600-625`) | entity rules admitted; the four forwarded tests; no `UpdateWatchBuckets`, `KeyRule` or GRAPH_STATUS reader (grep: 0). semteams qualifies after PR 12 (`design.md:87-92`) |
| semboids | rule-processor with a core nats input `zone_events`, no kv-watch, no `entity.pattern` (`configs/flock.json:199-233`) | nothing |

**Adopter seam inventory (config author):**

1. **What they must know today (pin):**
   (a) list every rule pattern again in `entity_watch_buckets`, or the rule never fires — silently; semteams wrote a
   contract test for it;
   (b) the `kv-watch` port is required in the defaults but ignored;
   (c) `debounce_delay_ms` above 0 drops intermediate states;
   (d) startup-wait budget exhaustion latches the processor degraded for its lifetime.
2. **If they do nothing:** a rule whose pattern no watch pattern reaches loads and never fires. They find out nowhere
   (no error, no log).
3. **What they should have to know:** nothing about the watch set. The rules already say which entities they watch.

## 10. Harness rewrites in the carried tests (pin counts)

| File | sleep | `Eventually` | `WithTimeout` | `t.Parallel` | tag |
| --- | --- | --- | --- | --- | --- |
| `entity_watcher_atomic_bootstrap_test.go` | 4 | 0 | 0 | 9 | unit |
| `entity_watcher_debounce_test.go` | 7 | 0 | 0 | 0 | unit (drop) |
| `entity_watcher_debounce_integration_test.go` | 2 | 0 | 7 | 0 | integration |
| `entity_watcher_integration_test.go` | 6 | 3 | 2 | 0 | integration |
| `entity_watcher_hardening_integration_test.go` | 0 | 3 | 1 | 0 | integration |
| `readiness_integration_test.go` | 0 | 2 | 6 | 0 | integration |
| `readiness_test.go` | 1 | 0 | 0 | 0 | unit |
| `state_cleanup_integration_test.go` | 0 | 1 | 1 | 0 | integration |
| `lifecycle_runtime_test.go` (carried ranges) | 0 | 0 | — | 0 | unit |
| `rule_integration_test.go` (carried ranges) | 9 | 7 (`WithTimeout` + `Eventually`, combined) | | 0 | integration |
| `entity_rule_pattern_selection`, `generation`, `fence`, `graph_state_contract`, `schema` | 0 | 0 | 0 | 13/6/3/1/3 | unit |

Totals: 29 sleeps; ~42 own-deadline sites; `t.Parallel` in integration files: 0; skips: 0. Fixed port:
`lifecycle_runtime_test.go:99` `nats://localhost:4222`, in `:97-213`, not PR 10's ranges.

## 11. `fire_every_n_events` on the entity path (decision 2)

PR 7 put the gate inside `fire`. It is per rule and key, persisted in `FireState.MatchCount`; entry and while_true are
counted and gated; exit and recovery are not (`fire.go:117-129`; `state_tracker.go:71`). Proof: `TestFireEveryN`
(`rule-core-07/design.md:127-129`). PR 7 D5 supersedes the split plan's "gates the actions on the entity path"
correction (`split.md:85-86`; #789 PR 7 forward: "No every-N gate of its own"). The entity path calls
`actionExecutor.evaluate` keyed by the entity ID and adds no gate. On PR 9's message path an unkeyed message applies no
every-N (`evaluation.go:210-219`); entity input is always keyed.

## 12. Problem shapes and nearest instances

| Shape | Nearest instance on main | Note |
| --- | --- | --- |
| follow `ENTITY_STATES` and publish readiness | `graph/follower` (4 adopters: graph-index, graph-embedding, graph-lexical, graph-clustering; `git grep -l graph/follower`); ledger precedent: "own watch, reset latch, status bucket, heartbeat and readiness.go not carried (D1; ADR-108, #109)" (`docs/admission-ledger.yaml:4706-4708`) | design D1 |
| one declared input decides what is read | graph-index/embedding/lexical refuse a kv-watch that is not "every ENTITY_STATES key with no history" (`processor/graph-index/config.go:44-56`; `graph-embedding/config.go:79-99`) | design D2 |
| per-key damage record | `follower.ReportDamaged` (`damaged.go:18-38`) | F3 |
| debounce then re-read current truth | graph-embedding `cache.NewCoalescingSet` (`component.go:363`); graph-index's own coalescer | design |
| retry a transient failure with no redelivery | none in-process. Message path: Nak with delay (`input.go:31`, `settle.go:66`) | establishes a shape |

## 13. Collision table (entity watch and readiness producer)

| Dimension | Evidence |
| --- | --- |
| Semantic class | follow `ENTITY_STATES`; say "startup replay done" |
| Owners | `graph/follower` (`follower.go:1-24`); `pkg/lifecycle` pattern watch (`manager_query.go:216-223`, a workflow reader per ADR-108 `:162-164`); `output/websocket` view; pin rule watcher |
| Catalogs | `kvcatalog` rows for `ENTITY_STATES`, `GRAPH_STATUS` (`graph/constants.go:6`, `:73`) |
| Status | `GRAPH_STATUS` keys (`watcher.go:50-67`); Health (`processor.go:253-258`); follower `Stuck` (`follower.go:395`) |
| Lifecycle | follower `Open`/`Run(ctx)` (`:155`, `:232`); rule `drain` (`delivery.go:254`) |
| Ownership | one shared connection (`processor.go:57-59`); per replica, no work split for KV watches |
| Readers | `KeyRule`: none in repo or consumers (§5) |
| Writers | follower publisher; pin `readiness.go:171-188` |
| Recovery | lost feed declared until restart (`follower.go:16-20`); pin latches degraded (`entity_watcher.go:57-64`) |

## 14. Brief hypotheses checked

- "the entity message as a registered payload": no reader after decision 1 (F4).
- "readiness uses `graph.BucketGraphStatus`, `NewPublisher`'s error, no `EnsureBucket`/`ProducerNames`/`reset_required`":
  confirmed (§3).
- "`OpenCatalogReader`, keyed `UnmarshalEntityState`": confirmed.
- "`NewCoalescingSet` error, `Shutdown(ctx)`": confirmed.
- "`Version` dropped": confirmed.
- "`fire_every_n_events` gates on the entity path": superseded by PR 7 D5 (§11).
- "the fence moves here": D1 of PR 7. The fence covers overlapping watchers and revision-0 deletes. Main has keyed lanes
  (one key at a time, `delivery.go:18-22`) and, if there is one watch, no overlapping watchers. A delete leaves no
  record to fire exit on a second time (`state_tracker.go:224-242`; `evaluation.go:81-85`). Measured premise, not
  settled.

## Not checked

- No probe at nats.go v1.55.0 was run; §6 (a)-(b) stay open until the design names its probe.
- ADR-068 and ADR-079 at the pin were not re-fetched.
- `pkg/lifecycle`'s own pattern watch was not read beyond its line cite.
- The pin's lifecycle suite was not run (no adapter exists).
