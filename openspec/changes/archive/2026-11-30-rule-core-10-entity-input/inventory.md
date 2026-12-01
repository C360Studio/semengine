# Inventory: rule-core-10-entity-input

base: `6019fb9133965a8bd17eefe982fc5a1a43e5eadc` (the empty claim commit on `claude/rule-core-10-entity-input`, on
origin/main `49b5472e`; draft PR #824). Pin copy: a `git archive 8b99efe9` of SemStreams in a scratch directory (local
only). Consumers, files only: semteams `c8571b34`, semboids `37dbdb08`. Architect: claude (claude-opus-5-5).

Question: what does PR 10 carry? The split plan gives it as "`ENTITY_STATES` watch, bootstrap, generation, debounce,
readiness; the entity message as a registered payload" (`archive/2026-11-25-design-rule-core-split-plan/split.md:20`).
This inventory holds that against the split plan's binding PR 10 corrections (`split.md:80-86`), owner decisions 1 and
2 (`design.md:25-66`), and every forward on #789 (§ 15).

Track: `design`. The change edits the `rule-processor` requirement "Only what an input can feed is accepted"
(`openspec/specs/rule-processor/spec.md:123-147`) and reaches the readiness and follower capabilities. Lifecycle
owner: `Processor`, which PR 8 ported.

## 1. Size (measured at the pin, `wc -l` and `sed -n a,bp`)

| Production (pin) | Range | Lines | Notes |
| --- | --- | --- | --- |
| `entity_watcher.go` | whole | 1,075 | `UpdateWatchBuckets` and its rollback `:296-441` (~146) have no production caller but `runtime_config.go:91` (F6) |
| `readiness.go` | whole | 229 | does not compile on main (§ 3) |
| `entity_evaluation_fence.go` | whole | 227 | sent by PR 7 (`rule-core-07/inventory.md:24`) |
| `message_handler.go` | `:235-386` | ~152 | `evaluateRulesForEntityState` `:246-362`, `entityStateToMinimalMessage` `:368-386`; PR 9 took `:364-366` |
| `processor.go` | fields `:121-179`; Start `:929-950`; Health `:499-515`; cleanup `:1287-1320`; `:1351-1395`; own-write `:1557-1683` | ~350 | PR 8 forwarded `:1570-1683` |
| `config.go`, `factory.go`, `schema.go` | `config.go:38-56`, `:197-219`, debounce codec; `factory.go:71-91`; `schema.go:31-51` | ~102 | PR 8 refuses these four keys (`rule-core-08/design.md:70-74`) |
| `metrics.go` | `debounceDelaysTotal`, `stateTransitionsTotal`, entity evaluation collectors | ~15 | |
| `owner_lane.go` | whole | 167 | only if `UpdateWatchBuckets` lands here (`rule-core-07/design.md:36-39`) |
| **total** | | **~2,150** (+167) | |

| Test (pin) | Lines | Carried range | Notes |
| --- | --- | --- | --- |
| split row 10, ten files | 3,684 | as `split-plan/inventory.md:24` | `entity_watcher_debounce_test.go` (221) tests `CoalescingSet`, which `internal/cache/coalescing_set_test.go:23` already covers; `entity_state_identity_test.go:123-233` tests message keys (PR 9, `message_path.go:68`); `entity_watcher_generation_test.go` (345) tests `UpdateWatchBuckets` |
| `entity_evaluation_fence_test.go` | 139 | whole | `:13-56` tests `awaitEntityBorrowSettlement` |
| `revision_tracking_test.go` | 163 | whole | own-write tracker |
| `state_cleanup_integration_test.go` | 95 | whole | delete → `DeleteAllForEntity` |
| `lifecycle_runtime_test.go` | 94 | `:30-96`, `:244-270` | `:97-213` goes with the owner lane |
| `processor_debug_test.go` | 266 | `:44-309` | asserts fields main's `debugStatus` lacks (`processor.go:99-103`) |
| startup-wait, `config_test`, `graph_state_contract`, `reader_capabilities` | 468 | whole | `graph_state_contract_test.go:9-45` asserts the global latch (F3) |
| `schema_test.go` | 23 | `:60-82` | |
| `rule_integration_test.go` | 496 | `:71-221`, `:504-659`, `:772-964` | `:504-659` needs `UpdateWatchBuckets` |
| **total** | **~5,428** | | |

Consumer tests forwarded to be re-proved here as processor tests on NATS (§ 15): semteams
`test/contract/rule_family_consumer_test.go` (301), `test/contract/research_loop_budget_test.go` (555),
`cmd/semteams/approvalpause/rule_order_test.go` (279) and `test/contract/autoresearch_reply_integration_test.go` (429).
Docs that come with the code: `processor/rule/docs/entity-watching.md` (478 lines) and the rule half of
`entity-or-bucket` (`split.md:108`; deferred at `.agents/skills/entity-or-bucket/SKILL.md:64-65`).

Carried pin lines: ~2,150 production + ~5,428 test = **~7,580**, against a guide of 3,000.

## 2. Shape sweep (pin copy; disposition basis per protocol "Bounded port scope")

| # | Finding (pin `path:line`, text) | Shape | Disposition (basis) |
| --- | --- | --- | --- |
| F1 | `config.go:41` declares `EntityWatchBuckets` (key `entity_watch_buckets`); `config.go:225` declares a default kv-watch port `entity_states`; `processor.go:1052-1055` skips it: "Entity state watches are owned by the dedicated watcher lifecycle" | second spelling: which entities feed the processor is stated by the processor key, by a port that is parsed and never read, and by each rule's `entity.pattern` (main `definition.go:78`) | **required**: one fact drives the watch, and no declaration is accepted and ignored [surface audit (b); AGENTS § 1 strict config]. Which spelling stays is a design question. semteams cross-checks the two today (`test/contract/predicate_contract_test.go:600-625`). If rule patterns drive the set, PR 12's hot activation of an entity rule would change a watch set that ADR-094 fixes at boot (§ 8) |
| F2 | `entity_watcher.go:99-133` startup wait; `:186-214` bootstrap progress; `readiness.go:109-202` heartbeat and publisher; `:207-228` gauges | copied shell of existing owners: `graph/follower` (`follower.go:155-219`, `:246-279`, `:337-373`) and `pkg/graphview` (§ 13) | Rewriting is **required** [build: § 3]. A rewrite is new code, not retained pin structure, so Bounded port scope's optional exception does not cover a second startup wait, heartbeat, publisher or gauge set: the rewrite reuses an existing owner, or the design records the measured mismatch. Measured: the follower holds one `WatchAll` (`follower.go:251`; ADR-108 D4); the pin holds one pattern watch per pattern (`entity_watcher.go:224`); `KeysOnly` exists (`follower.go:97-101`); every earlier kv-watch port adopted the follower and dropped its own readiness (`docs/admission-ledger.yaml:4706-4708`) |
| F3 | `entity_watcher.go:1018-1034`, `markGraphStateResetRequired`: "latches rule evaluation off until the process is restarted"; `processor.go:121-128`; `entity_watcher.go:57-64` | process-wide kill switch on one damaged value | **required** correction [ADR-109 amendment (`109-ready-after-boot.md:5-11`, `:100-106`); ADR-074's port header (`074-canonical-predicate-contract.md:14-22`)]. This **changes** a pin decision: pin ADR-079 keeps "rule kill switch once poison is consumed ... restart per their class contract" (`079-…md:68-72`) and sticky reset for projection owners (D3, `:38-46`). The design names that change for the judge. #657 ruling 3 / #658 covered the three graph components, not rule |
| F4 | `message_handler.go:369-386`: `payload := message.NewGenericJSON(payloadData)` holding `time.Now()` and `entityState.Version` | `GenericJSON` built from known fields (`semengine-architect.md:129-131` names this site) | AGENTS § 4 **`adapt` item**. Stated reason: no reader after owner decision 1. The message's one reader is `ruleInstance.ExecuteEvents(messages)` (`message_handler.go:206`, in `fireRuleActions` `:176-232`), the graph-event path decision 1 dropped (`design.md:25-48`); `publishRuleEvent` (`publisher.go:175-231`) does not read it. Searches: at the pin, `entityStateToMinimalMessage` and `"kv-watch"` appear in production only at `message_handler.go:355-385`; on main, `git grep -n 'entity\.state\.v1\|Category: *"state"' -- '*.go'` returns 0. Not registering it changes an owner-approved deliverable (`split.md:20`, `:80-82`; #789 "Carries"), so it needs a judge or owner ruling. `graph.EntityState` has no `Version` (`graph/types.go:23-43`; ADR-110 `:110`) |
| F5 | `processor.go:145-147` "TEST SEAM only" `statusInterval`; `:173-175` `entityWatcherPrepare`, `entityBeforeDispatch`, `entityBeforeEvalLock`; `entity_evaluation_fence.go:31-35` "Test seams are zero in production"; `entity_watcher.go:443-445`, `:995-1003` unmanaged "legacy" handlers; `:870-876` `evaluateEntitiesInBatchWithFetcher` | unexported test-only code in production | **required**: not carried as back doors [AGENTS § 4]; the tests are rewritten through production seams |
| F6 | `entity_watcher.go:301`, `func (rp *Processor) UpdateWatchBuckets(...)`, plus generation `:186-214` | exported, with no production reader (pin: only `runtime_config.go:91` calls the unexported path; semteams and semboids: 0) | drop [surface audit (a)]. ADR-094 keeps entity-watch buckets fixed at boot (`094-…md:90-92`), so even PR 12 has no allowed caller; the pin's `runtime_config.go:83-94` contradicts the ADR |
| F7 | `docs/entity-watching.md:40-47` says "the authoritative `ENTITY_STATES` guard remains active"; `entity_watcher.go:22-28` says "There is no dedicated ENTITY_STATES contract-guard watcher" | documented behaviour no code has | **required** in the carried doc [surface audit (c)] |
| F8 | `readiness.go:207-228`, `readinessGaugesOnce sync.Once` | package-level registration singleton | **required** [metric-registry rule; #68 class; build: `graph/readiness/gauges.go:41`, `:103`] |
| F9 | `processor.go:934-936`: watch failure logged at Warn, Start continues; `:945-946` the same for the publisher | Start succeeds with entity input dead | declared (latch, Warn, Health); required only if the design rules that Start fails |
| F10 | `entity_watcher.go:502`, `:528-538`, `:548-566` mark every pre-marker entry bootstrap; `entity_evaluation_fence.go:211-215` admits by revision only | no once-per-key-and-pass bootstrap admission | **required** [PR 7 judged D2, forwarded on #789; § 15] |
| F11 | `entity_watcher.go:706-728`, `encodeEntityWatchPendingKey` | a struct encoded in a string | optional; leaves with F6 |
| F12 | `metrics.go:173` help text "Coalesced updates due to debouncing" against `entity_watcher.go:915-918` | metric counts something other than its help says | optional |
| F13 | `processor.go:1574-1580` `defaultRevisionTTL = 5 * time.Minute`; `:1666-1683` sweeper | in-memory own-write skip pruned by wall clock | design question; main's triple writer drops the revision (§ 3) |
| — | classification by error text: none (the only `strings.Contains` is `entity_watcher.go:720`, a separator check). Context retained: none (`managedEntityWatcher` keeps only `cancel`, `:186-195`). `context.Background` or `TODO`: 0 | | |

## 3. Main's API against the pin's calls

| Pin use | Main at base |
| --- | --- |
| `gtypes.OpenCatalogReader` (`entity_watcher.go:113`, `:127`, `:1051`) | `kvcatalog.OpenCatalogReader` (`graph/kvcatalog/kvcatalog.go:293`), "NEVER creates" (`:286-292`) |
| `gtypes.UnmarshalEntityState(data, &s)` (`entity_watcher.go:767`, `:1065`) | `graph.UnmarshalEntityState(key, data, &entity)` (`graph/entity_predicate_contract.go:288`) |
| `graph.IndexStateResetRequired` (`readiness.go:83`) | gone; the states are building, ready, degraded (`graph/index_status.go:144-146`); code `ErrorCodeGraphStateResetRequired` (`graph/state_contract.go:14`) |
| `readiness.EnsureBucket` (`readiness.go:191`), `readiness.BucketGraphStatus` | `kvcatalog.EnsureCatalogBucket(..., graph.BucketGraphStatus)` (`graph/constants.go:73`; `follower.go:193`) |
| `readiness.NewPublisher` with one result (`readiness.go:199`) | returns `(*Publisher, error)` (`graph/readiness/publisher.go:41`) |
| `readiness.ProducerNames` (`readiness.go:224`) | gone; `NewGauges(subsystem string)`, `NewRevisionGauges` (`gauges.go:41`, `:81`) |
| `readiness.KeyRule` | `"rule"`, one key for every pack (`graph/readiness/watcher.go:65-67`) |
| `cache.NewCoalescingSet` with one result; `.Close` (`processor.go:930`, `entity_watcher.go:980`) | returns an error (`internal/cache/coalescing_set.go:74`); `Shutdown(ctx)` (`:195`); `Drain` (`:179`) |
| `entityState.Version` (`message_handler.go:380`) | dropped (`graph/types.go:23-43`) |
| `resource.NewWatcher` (`entity_watcher.go:104-120`) | `internal/resource/watcher.go:66`; the follower wraps it (`follower.go:172-181`) |
| `EvaluateEntityState`, `statefulEvaluator.Evaluate` (`message_handler.go:302-308`, `:329`) | gone; `actionExecutor.evaluate(ctx, states, r, evaluation{entity: ...})` (`evaluation.go:185`, field `:23-24`); patterns matched with `semtypes.MatchEntityIDPattern` (`pkg/types/entity_id.go:169`) |
| `shouldSkipRule` / `trackRuleRevision`, fed by `triple_mutator.go:54-55`, `:87-88` | the writer drops the revision (`triple_writer.go:130-133`) and its rule-ID parameter is `_` (`:57`, `:99`); `git grep trackRuleRevision` returns 0 |
| `DeleteAllForEntity` (`entity_watcher.go:857`) | `state_tracker.go:224-242`, filter `packID+".*."+entityID` (`:234`) |

Test-side drift: the carried tests build `NewProcessor(nil, &cfg)` (for example `graph_state_contract_test.go:13-15`)
and use `natsclient.NewTestClient`, and they read private latches. Main builds through `Register` → `newFactory`
(`register.go:34-97`) and natsfixture. Every carried test is a rewrite.

## 4. What PR 9 built on main that PR 10 reuses

| Piece | Main | Where the entity path plugs in |
| --- | --- | --- |
| Run context | `processor.go:342`: `context.WithCancel(context.WithoutCancel(ctx))`; cancel kept in `runState` (`delivery.go:47-89`) | the watch runs under it, or under a child that drain ends first (graph-index `component.go:270-276`) |
| Keyed lanes | `KeyedPool`, 8 lanes, queue depth 64 (`delivery.go:23-26`, `:75-89`); `evaluate` → `SubmitBlocking(ctx, laneKey(in), job)` (`:168-177`); `laneKey` (`:200-205`) | `evaluation.go:181-183` requires one evaluation at a time per record, that is per (rule, key). Message rules are the enabled rules with no entity pattern (`processor.go:54-56`; `fedRules` `:175-197`), so an entity rule and a message rule never share a record. Sharing PR 9's pool is open, not required |
| Per-rule evaluation | `evaluateRule` (panic recovery, `attempted`) `message_path.go:121-150`; `evaluate` (read, step, bounded save) `evaluation.go:185-208`; `recordStep` replay guard and recovery `:76-85` | already entity-aware (`evaluation.go:93-97`, `:126`, `:230-257`) |
| `fire_every_n_events` | in `fire`, per rule and key, `MatchCount` in the record (`fire.go:117-129`; `state_tracker.go:71`) | nothing to add (§ 11) |
| Firings and notification | `announceFirings` (`message_path.go:153`); `firings_total` (`metrics.go:72-74`) | takes an inbound message today; needs generalising |
| Settlement | `decide` (`settle.go:66`); reasons (`settle.go:14-42`); `transientRetryDelay` 5 s (`input.go:31`) | a KV watch has no ack; entity outcomes need their own disposition |
| Halt | `haltIntake` (`delivery.go:146-166`); `runJob` starts nothing once halted (`:181-188`) | the entity watch joins the halt (PR 9's forward) |
| Drain | `drain`: consumers, subscriptions, `WaitConsumerHandlers`, helpers, `pool.Shutdown(ctx)`, then `cancel()`; a context that ends first keeps everything (`delivery.go:254-294`); `cleanup` (`processor.go:373-388`) | the watch stops through `kvwatch.Stop` (`internal/kvwatch/kvwatch.go:72`, `DrainBudget` 5 s), the stop-and-join for a KV watch; open it through `kvwatch.Open` (#806). In-flight submits join before `pool.Shutdown` |
| Health | `p.lifecycle.Health(run.haltReason())` (`processor.go:253-258`) | entity stuck states (damaged entities, a lost feed) need a reason here |
| Refusals to lift | kv-watch: `messageInput` (`config.go:167-171`); entity rule: `fedRules` (`processor.go:175-196`, cause `:184`); spec `rule-processor/spec.md:123-147` | |
| Lifecycle suite | `processor_integration_test.go:134-145`, `:412-430`; `Observe` at `:100-101` | `Observe` must also list the watch |

## 5. Connection ownership, readiness and boot

| Question | Pin | Main |
| --- | --- | --- |
| Which connection carries the watch | the processor's deps client (`entity_watcher.go:113`) | `deps.NATSClient`, "the component manager owns it" (`processor.go:57-59`, `:164-165`); the follower takes `cfg.Client` (graph-index passes its deps client, `component.go:244-246`); no per-watch connection exists |
| Boot cost of another whole-bucket reader | — | `docs/boot.md:61-71`: every reader replays over the one connection; "Revisit the number when a release adds a whole-bucket reader". semteams watches `c360.*.*.*.*.*` (`configs/flow-bootstrap.json:274-278`). A watch carrying values meets #750 (64 MiB per subscription); graph-index avoids it with `KeysOnly` (`component.go:250-253`) |
| Kind of watch | one `bucket.Watch(ctx, pattern)` per pattern, with values, not updates-only (`entity_watcher.go:224`, `:199-200`) | the follower and graphview each hold one `WatchAll` (`follower.go:251`; `pkg/graphview/doc.go:1-5`) |
| Startup wait | `startup_attempts`, `startup_interval_ms`, defaulting to 30 × 500 ms (`config.go:43-51`, `:197-219`) | the same keys on every follower adopter (`graph-index/config.go:26-27`, `graph-embedding/config.go:41-42`, `graph-lexical/config.go:39-40`, `graph-clustering/config.go:58-59`); the follower returns a transient error from `Open` (`follower.go:178-181`) |
| Readiness key | `GRAPH_STATUS` key `rule`; ready once every generation has seen its marker; no revision gauges (`readiness.go:48-106`, `:213-216`) | `KeyRule = "rule"` (`watcher.go:65-67`); no reader in this repo (#635); a pin test reads it (`test/e2e/scenarios/stages/entities.go:61`); semteams reads none |
| Two packs, one key | one key | still one key; the follower derives its gauge subsystem from the key (`follower.go:201`), so two packs overwrite each other's envelope. Multiple packs are supported (#815, `d212799c`) |
| Envelope semantics | `building`/`ready`; latches outrank the rest (`readiness.go:77-106`) | follower: watermark, `bootstrap_complete` at the snapshot target, the damaged record, degraded after 30 s with no completion (`follower.go:104-109`, `:266-275`, `:477-545`); ADR-109 D2: Health from named stuck states, a damaged entity clears with no restart (`109-ready-after-boot.md:100-106`) |
| What rule answers | — | ADR-109 D1 withholds a worker's query replies during the replay; the rule processor answers no queries, so it withholds none |
| `deps.Platform` | pin `processor.go:49` | the entity path mints nothing; `docs/boot.md:154-156` is unaffected |

## 6. Pin probe and library behaviour

Runs on the pin copy, Go 1.26.4. The pin pins nats.go v1.52.0 and nats-server v2.12.4; main pins v1.55.0 and v2.15.3.

- Unit tests, `go test -count=1 -race -run <entity, readiness, revision, debounce, watcher, fence, startup-wait and
  debug-status tests> ./processor/rule/`: ok, 126 tests.
- The same set at `-count=5 -cpu=1 -shuffle=on`: ok.
- `-tags integration`: `TestIntegration_EmptyPatternStillDeliversTheNilSentinel`,
  `..._EmptyReplayIsAuthoritativelyNothingToDo`, `..._NonEmptyReplayReportsScope`,
  `TestEntityWatcher_DeletedEntityCleansRuleState` and `TestEntityWatcherHardeningRealNATS` all pass.
- `-tags integration`: the eight `TestIntegration_Processor_Debounce*` tests, `TestEntityWatcher_RuleTriggerDebouncing`,
  `_BoundedEvaluations`, `TestIntegration_RuleStopAfterAcceptedStartParentCancellation`, `_KVEntityStateWatch`,
  `_DynamicWatchPatterns` and `_TransitionOperator_UpdateKV` all pass.
- Lifecycle suite on the pin: not run, because the pin has no adapter. Main runs it (`processor_integration_test.go:134`).

How the pin behaves:

- **Bootstrap.** Values arrive, then a nil marker, then live entries. The marker also arrives when the pattern matches
  nothing (`readiness_integration_test.go:34`, at v1.52.0). Bootstrap entries bypass the debounce
  (`entity_watcher.go:812`). There is no once-per-key admission (F10).
- **Debounce.** At 0, each live entry is evaluated on the watcher goroutine. Above 0, entries are coalesced and the
  batch re-reads current state with bootstrap false; a missing key becomes a revision-0 delete
  (`entity_watcher.go:878-962`, `:1050-1075`).
- **Delete.** The fence admits it, pending work is removed, the rules are evaluated, then `DeleteAllForEntity` runs
  (`:784-801`, `:849-864`).
- **Own-write skip.** Per rule and entity, used once, pruned after 5 min (`processor.go:1557-1683`;
  `message_handler.go:284`).

Library statements that need a probe at main's version, or the words "not promised" (ADR-112):

- (a) A pattern watch with no matching key delivers the marker. No probe on main; the follower probes only `WatchAll`
  (`follower_integration_test.go:498-565`).
- (b) Each key is delivered once before the marker. No probe anywhere, and PR 7 calls it not promised
  (`rule-core-07/design.md:53`).
- (c) The order of keys within a watch is not promised (`follower.go:59-61`).
- (d) How long a lost feed takes to show (`follower.go:21-23`).

Open PR #761 moves nats.go to v1.56.0, so a probe runs at whatever version main pins when PR 10 merges.

## 7. Open issues and pull requests

Queries: `gh issue list --state open --search <q> --limit 200` for `rule`, `coalescing`, `kvcatalog`, `readiness`,
`follower`, `entity_watch`, `debounce`, `bootstrap` and `ENTITY_STATES`. Each hit was read, and comments were grepped
for the package and its names.

| Issue | What it names | Recommendation |
| --- | --- | --- |
| #789 | this unit | **retire** (`Closes #789`) |
| #109 | follower and shell, "adopted by the four followers" | stays; comment the rule site if the follower is adopted |
| #477 | `pkg/graphview` adoption (ADR-081), "per site: does a shared view fit" | stays; the design says whether rule fits |
| #110 | readiness envelope refactor | stays |
| #635 | readiness `Watcher` has no reader | stays; PR 10 publishes and reads nothing |
| #806 | open KV watches through `kvwatch.Open`; lists `follower.go:251` | stays; PR 10's watch opens through it or inherits the follower's site |
| #750 | follower slow consumer when values are carried | stays |
| #821 | a key listing can miss a key overwritten mid-listing; names `processor/rule/state_tracker.go:137` (now `:234`) | stays; PR 10 is the first production caller of `DeleteAllForEntity` |
| #704 | closed-loop control | stays (own-write feedback) |
| #68 | `sync.Once` registration | stays; comment the site `readiness.go:207-219` (not carried) |
| #195 | `natsfixture.Open` adoption; "Change 6: `processor/rule` 20" | stays; the rewritten tests use natsfixture |
| #703 | deadline timer; names `processor/rule/stateful_evaluator.go:202` | stays (PR 14) |
| #196, #554, #502 | adoption and test own-deadline lists | stay |
| #790, #791 | PR 11, PR 12 | the owner lane lands with its first submitter (`rule-core-07/design.md:36-39`) |
| #24, #9 | epics | stay |
| #813, #815 | closed: #817 (`7a36f132`), #818 (`d212799c`) | — |

Hits that use the word and do not name the package: #820, #823, #730, #602, #775, #765, #108, #734, #781, #141, #712.

Open PRs (`gh pr list --state open`): #824 (this claim, draft, 0 files), and Dependabot #760 to #764. **#761** moves
nats.go to v1.56.0, which is the probe version. No PR overlaps a capability.

## 8. ADRs

| ADR | In `docs/adr` | What it decides for this code | What PR 10 must honour |
| --- | --- | --- | --- |
| 066 Honest readiness | yes | envelope; completion watermark | the envelope as main computes it |
| 068 Retention and GC | no (pin `068-…md`) | D1: live graph buckets set no TTL or binding `MaxBytes` (`:190-207`). "Never creates" is the pin code's consequence (`entity_watcher.go:80-91`) | a reader opens through `OpenCatalogReader`, which never creates; port it or say why not |
| 074 Canonical predicate contract | yes | port header: damage is a per-key record, no sticky reset (`:14-22`). Body: on an `ENTITY_STATES` watch, PUT and CREATE pass the canonical decoder; DEL and PURGE are tombstones driving entity-removal cleanup, counted as terminal replay work and never decoded; a transport failure does not latch (`:99-103`) | F3; the delete path; replay counting |
| 079 Per-entity poison | no (pin `079-…md`) | D2: no dedicated guard watchers; it retires the rule processor's full-firehose guard (`:19`, `:33-37`). D3: projection owners keep sticky whole-view reset (`:38-46`). Consequences keep the "rule kill switch once poison is consumed" (`:68-72`) | **changed** by F3; the design names this change for the judge |
| 081 Graph view subscription | yes | one `WatchAll` feeding one validated current-state view, coalesced and fanned out; an error poisons the key (`pkg/graphview/doc.go:1-15`) | same-class owner (§ 13) |
| 083 Readiness as distributed state | yes | the rule key | one key per producer |
| 084 Readiness licenses health | yes | D2: the bootstrap target and the `bootstrap_complete` latch (cited by ADR-108 D4); amended by ADR-109 to information (`109-…md:217-218`) | what "complete" means |
| 088 Per producer | yes | D1 per producer; D5 rule bootstrap per watcher generation (`:77-82`), kept as information only (`109-…md:223`) | generation exists only with a watch set that changes at runtime (F6) |
| 094 Boot-only composition | yes (its rule parts are not ported) | the component envelope is fixed at boot, "including ports, dependencies, entity-watch buckets"; only rule definitions hot-activate (`:88-92`) | F6 (no caller is allowed); F1 (pattern-driven sets against PR 12) |
| 108 Shell and follower | yes | D4 and D5 for `processor/graph-*`; amended: no reset latch | binds "a graph processor that projects"; rule is not named |
| 109 Ready after boot | yes | rule is named a worker (`:31-37`, `:52`); Health from named stuck states; damage clears in process (amended `:5-11`) | Health; F3 |
| 110 Write seam | yes | no `Version` (`:110`) | F4 |
| 111 Durable execution | yes | `RULE_STATE`; retry only a typed transient failure (D3) | the retry rule in § 15 |
| 112 natsclient contract | yes | library statements are probed | § 6 |
| 113 Start context | yes | one run context | Start and run split |

Searches: `grep -n -i 'rule\|bootstrap'` over 066, 074, 081, 083, 084, 088, 094 and 108 to 113 on main; pin 068
and 079 read at the lines cited.

## 9. Consumers and the adopter seam

| Consumer | What it sets | What it needs from PR 10 |
| --- | --- | --- |
| semteams | `entity_watch_buckets: {ENTITY_STATES: ["c360.*.*.*.*.*"]}` and a kv-watch input (`configs/flow-bootstrap.json:274-287`; `e2e-flow-bootstrap.json:239-249`); 50 rule files with `entity.pattern`; `rule.Register` (`internal/runtimecatalog/components.go:36`); contract tests pin the key (`test/contract/flow_bootstrap_test.go:149-173`, `predicate_contract_test.go:600-625`) | entity rules admitted; the four forwarded tests; no `UpdateWatchBuckets`, `KeyRule` or GRAPH_STATUS reader (grep: 0). It qualifies after PR 12 |
| semboids | a core nats input only; no kv-watch and no `entity.pattern` (`configs/flock.json:199-233`) | nothing |

Adopter seam (a config author who has never read this code):

1. **What they must know at the pin.**
   - (a) Every rule pattern has to be listed again in `entity_watch_buckets`.
   - (b) The kv-watch port is required and then ignored.
   - (c) A positive debounce drops intermediate states.
   - (d) Running out of startup attempts latches the processor degraded until restart.
2. **What happens if they do nothing.** A rule that no watch pattern reaches loads and never fires.
3. **Where they find out.** Nowhere.
4. **What they should need to know.** Nothing about the watch set: the rules already say which entities they watch.

## 10. Harness rewrites (pin counts per carried file)

| File | sleep | `Eventually` | `WithTimeout` | `t.Parallel` | tag |
| --- | --- | --- | --- | --- | --- |
| `entity_watcher_atomic_bootstrap_test.go` | 4 | 0 | 0 | 9 | unit |
| `entity_watcher_debounce_test.go` | 7 | 0 | 0 | 0 | unit (dropped) |
| `entity_watcher_debounce_integration_test.go` | 2 | 0 | 7 | 0 | integration |
| `entity_watcher_integration_test.go` | 6 | 3 | 2 | 0 | integration |
| `entity_watcher_hardening_integration_test.go` | 0 | 3 | 1 | 0 | integration |
| `readiness_integration_test.go` | 0 | 2 | 6 | 0 | integration |
| `readiness_test.go` | 1 | 0 | 0 | 0 | unit |
| `state_cleanup_integration_test.go` | 0 | 1 | 1 | 0 | integration |
| `rule_integration_test.go`, carried ranges | 9 | 7 combined | — | 0 | integration |
| pattern selection, generation, fence, graph state, schema | 0 | 0 | 0 | 13, 6, 3, 1, 3 | unit |

Totals: 29 sleeps; about 42 own-deadline sites; no skips; no `t.Parallel` in an integration file. Fixed port:
`lifecycle_runtime_test.go:99` (`nats://localhost:4222`), which is outside PR 10's ranges.

## 11. `fire_every_n_events` on the entity path (decision 2)

PR 7 put the gate in `fire`, per rule and key, with `FireState.MatchCount` in the record. Entry and while_true are
counted and gated; exit and recovery are not (`fire.go:117-129`; `state_tracker.go:71`; `TestFireEveryN`,
`rule-core-07/design.md:127-129`). PR 7 D5 replaces the split plan's entity-path correction (`split.md:85-86`; #789:
"No every-N gate of its own"). Entity input is always keyed, so the unkeyed exemption (`evaluation.go:210-219`) never
applies.

## 12. Problem shapes and nearest instances

| Shape | Nearest instance on main | Adopt? |
| --- | --- | --- |
| follow `ENTITY_STATES` for derived work; publish readiness | `graph/follower` (graph-index, graph-embedding, graph-lexical, graph-clustering); ledger precedent `admission-ledger.yaml:4706-4708` | design |
| one watch, current-state view, coalesced, per-key poison | `pkg/graphview` (`doc.go:1-15`; adopters `output/websocket/state.go:113`, `graph/embedding/vector_cache.go:78`, `processor/graph-query/community.go:87`) | design (#477) |
| one declared input decides what is read | `graph-index/config.go:44-56`; `graph-embedding/config.go:79-99` | design |
| per-key damage record | `follower.ReportDamaged` (`damaged.go:18-38`); graphview poisoned keys | F3 |
| debounce, then re-read current truth | graph-embedding `cache.NewCoalescingSet` (`component.go:363`); graphview's tick | design |
| retry a transient failure with no redelivery | none in process; the message path Naks with a delay (`input.go:31`, `settle.go:66`) | establishes a new shape |
| stop and join a KV watch | `kvwatch.Stop`, `kvwatch.Open` (`internal/kvwatch/kvwatch.go:72`) | yes |

## 13. Collision table (entity watch and readiness producer)

| Dimension | Evidence |
| --- | --- |
| Semantic class | follow `ENTITY_STATES`; say when the startup replay is done |
| Owners | `graph/follower` (`follower.go:1-24`); `pkg/graphview` (`doc.go:1-15`); the `pkg/lifecycle` pattern watch (`manager_query.go:216-223`, a workflow reader per ADR-108 `:162-164`); the pin rule watcher |
| Catalogs | `kvcatalog` rows for `ENTITY_STATES` and `GRAPH_STATUS` (`graph/constants.go:6`, `:73`) |
| Status | `GRAPH_STATUS` keys (`watcher.go:50-67`); Health (`processor.go:253-258`); follower `Stuck` (`follower.go:395`); graphview's degraded path (`doc.go:5`) |
| Lifecycle | follower `Open` and `Run(ctx)` (`:155`, `:232`); graphview `Run`; `kvwatch.Stop` (`kvwatch.go:72`); rule `drain` (`delivery.go:254`) |
| Ownership | one shared connection (`processor.go:57-59`); every replica holds its own watch, and nothing splits KV-watch work between replicas |
| Readers | `KeyRule`: none in this repo or the consumers |
| Writers | follower publisher; pin `readiness.go:171-188` |
| Recovery | a lost feed is declared until restart (`follower.go:16-20`); graphview poisons per key; the pin latches degraded (`entity_watcher.go:57-64`) |

## 14. Brief hypotheses checked

- The entity message as a registered payload: no reader after decision 1 (F4).
- The readiness and watch API drift: confirmed (§ 3).
- `fire_every_n_events` gating on the entity path: superseded by PR 7 D5 (§ 11).
- The fence moves here and must answer ruling item 4, "fence and lane justified or replaced; ... the fence's test
  fields not carried" (`rule-core-07/inventory.md:131-132`). The fence covers overlapping watchers and revision-0
  deletes (`entity_evaluation_fence.go:211-227`). Main evaluates one (rule, key) at a time (`evaluation.go:181-183`;
  keyed lanes `delivery.go:18-22`), and a processed delete leaves no record to fire an exit from again
  (`state_tracker.go:224-242`; `evaluation.go:81-85`). This is a measured premise for the design, not a settled one.

## 15. Forwards to PR 10 (#789 comments, PRs 7 to 9)

| # | Forward (source) | Measured in |
| --- | --- | --- |
| 1 | "The entity evaluation fence moves here. It covers overlapping deliveries and revision-0 deletions ... Answer ruling item 4 for it." (#789, PR 7 forward; `rule-core-07/design.md:32-39`) | § 1, § 14 |
| 2 | "No every-N gate of its own." (#789, PR 7) | § 11 |
| 3 | The watcher SHALL "admit at most one bootstrap snapshot per entity key and pass, and hand later deliveries over as live" (#789, PR 7; `rule-core-07/design.md:46-56`) | F10, § 6 (b) |
| 4 | The watcher SHALL "retry only a rule whose evaluation failed with no action run, alone on that admitted snapshot ..., only when the error is classified transient, and paced and bounded" (#789, PR 7; `design.md:57-61`); the reader is `fired.attempted()` (`rule-core-07/notes/4.1.md:32-34`; main `fire.go:88`) | § 4 Settlement, § 12 |
| 5 | The watcher SHALL "treat a sibling that already attempted an effect as consumed for the pass, including when its post-action save failed" (#789, PR 7; `design.md:61-62`) | § 4 |
| 6 | "State this SHALL in PR 10's spec delta and prove it with two rules A and B saved matching at revision 7: B's first lookup fails transiently and its second succeeds, and A and B each publish exactly once. That a KV watch replays each key only once is not promised; state and prove what the watcher relies on." (#789, PR 7; `design.md:65-66`) | § 6 (b) |
| 7 | "A lifecycle participant whose record read fails permanently (a decode error, say) fails every rule for that entity on every evaluation. That is loud, and it must not be retried as transient." (#789, PR 7) | § 4 Settlement |
| 8 | "The owner lane, if `UpdateWatchBuckets` lands before cron or hot reload, lands here with ruling item 4 for it." (#789, PR 7) | F6, § 8 (ADR-094) |
| 9 | "Admit entity input" (both refusals), "adds Health's stuck states, and adds the four keys PR 8 refuses as unknown: `entity_watch_buckets`, `debounce_delay_ms`, `startup_attempts` and `startup_interval_ms`" (#789, PR 8; `rule-core-08/design.md:46`, `:70-74`) | § 4 Refusals, F1, § 5 |
| 10 | semteams' two evaluator contract tests (`research_loop_budget_test.go:474`, `:503`; `autoresearch_reply_integration_test.go:71`) "drive the processor through its entity input"; `NewStateTracker` takes `(kv, packID)` (#789, PR 8) | § 1 |
| 11 | "Deleting an entity's records belongs to PR 10. `DeleteAllForEntity` deletes only its own pack's records." (#789, PR 8) | § 3, § 6 |
| 12 | #813 (closed by #817) | § 7 |
| 13 | PR 4's four semteams action test files, and PR 5's `update_kv` end-to-end test (pin `rule_integration_test.go:773-930`) (#789, PR 9; `rule-core-09/design.md:254-256`) | § 1 |
| 14 | "Entity input keys by the entity it watches; this unit should say how an entity rule and a message rule relate to that rule" (#789, PR 9) | § 4 Keyed lanes: their records never coincide; pool sharing is open |
| 15 | "The entity watch should join the same run state, drain and halt rather than add a second shape" (#789, PR 9) | § 4 Halt, Drain |
| 16 | `split.md:80-86` (binding PR 10 corrections) | F4, § 3, § 11 |
| 17 | ADR-088 D5 (per generation) | § 8 |

## Not checked

- No probe at nats.go v1.55.0 was run, so § 6 (a) and (b) stay open for the design.
- The pin's lifecycle suite was not run, because the pin has no adapter.
- The `pkg/lifecycle` pattern watch was read only at its line cite.
