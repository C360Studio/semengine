# Inventory: rule-core-08-processor

base: 3aeca344f0473ad27eda9f8d4f4a12451b025c6f (empty claim commit on `claude/rule-core-08-processor`, on origin/main
828ba23729f14fec65c684f533f3e0b36ee8541d; draft PR #812). Pin copy: `git archive 8b99efe9` of SemStreams, unpacked to a
scratch directory (local only). Consumers, files only: semteams c8571b341085c120bedd6b0a17e8ee2dfa8edfcc, semboids
37dbdb088438a2601c8556d012ab2c33bec85da2. Architect: claude (claude-opus-5-5).

Question: what PR 8 of the rule-core split carries ("`Processor` on `component.Lifecycle`, `Register` and its inputs
(families, lifecycle manager), strict config, metrics, status", `archive/2026-11-25-design-rule-core-split-plan/
split.md` row 8), against that plan's binding PR 8 corrections, the target-shape page, what PRs 2-7 sent forward
(§ 14), and #787's six forwarded obligations.

Track: `design` (adds the `rule-processor` capability; modifies `rule-state` and `rule-firing`). Lifecycle owner:
`Processor`, one.

## 1. Size (measured at the pin)

Partial files are counted by range, marked ~ where the range is an estimate.

| Production file | Lines | Carried (rewritten) | Moved | Dropped |
| --- | --- | --- | --- | --- |
| `config.go` | 265 | ~167 | `:38-56`, `:197-219`, the debounce halves of `:82-148` (~62) to PR 10 | `:26-33`, `:58-64`, `:239-248`, `:253-263` (36; the four dead keys) |
| `factory.go` | 172 | ~112 | `:71-91` entity and startup overlay (~19) to PR 10 | platform refusal `:117-129`, setter calls `:141-163`, logger default `:165-169` (~41) |
| `metrics.go` | 231 | ~30 (`active_rules`, `events_published_total`) | 8 collectors with writers in PRs 9-10 (~110) | 3 with no writer, 4 not carried, `sync.Once` and `MustRegister` (~90) |
| `processor.go` | 1,683 | ~700 of the shell ranges `:1-248`, `:249-336`, `:379-486`, `:487-577`, `:603-770`, `:847-1038`, `:1190-1440`, `:1475-1507` (1,179) | `:578-602` (25) to PRs 10-12; `:771-846` (76) to PR 11; `:1039-1189` (151) to PR 9; `:1570-1683` (114) to PR 10; ~480 of the shell ranges (input, cron and readiness fields and teardown steps) to PRs 9-11 | `:337-378` setters (42), `:1441-1474` `GetRuleMetrics` (34), `:1508-1569` reconcile check (62; PR 5's `builtin_reconcile.go:59`) |
| `rule_loader.go` | 273 | ~150 (`:56-87`, `:103-147`, most of `:152-273`) | cron branch (~18) to PR 11 | `:1-53` map round trip (target shape § 1), `:89-101`, `:153-165`, lifecycle attach, match counters (~105) |
| `schema.go` | 85 | ~55 | `:42-56` (~15) to PR 10; `:69-75` (7) to PR 12 | `watch_buckets` (~8; PR 2) |
| `status.go` | 21 | ~8 | fields with their writers (PRs 9-10) | — |
| `publisher.go` `:26-77` | 52 | 52 (PR 4 forward) | — | — |
| **total** | **2,782** | **~1,274** | **~1,080** | **~430** |

| Test file (pin) | Lines | Carried | Moved | Dropped |
| --- | --- | --- | --- | --- |
| split list (`config_ports` 43, `factory_integration` 194, `health_race` 34, `lifecycle_integration` 111, `rule_lifecycle` 28, `platform_test` 7) | 417 | 417 | 0 | 0 |
| `lifecycle_runtime_test.go` | 270 | `:1-29` (29) | `:30-96`, `:244-270` (94) to PR 10; `:97-213` (117) with the owner lane's first caller | `:214-243` (30; message cache) |
| `processor_debug_test.go` | 309 | `:18-43` (26) | 283 (debounce) to PR 10 | 0 |
| `config_startup_wait`, `factory_startup_wait`, `config_test`, `graph_state_contract`, `reader_capabilities` | 468 | 0 | 468 to PR 10 | 0 |
| `factory_platform_refusal`, `processor_platform_refusal` | 154 | 0 | 0 | 154 (no reader, design D10) |
| `status_test.go` | 504 | 0 | 0 | 504 (`encoding/json` round trips; owner ruling #707) |
| `mock_kv_test`, `log_capture_test`, `main_test` | 290 | 0 | 0 | 290 |
| `schema_test.go` (moved from PR 2 with `schema.go`) | 154 | `:1-59`, `:83-154` (131) | `:60-82` (23) to PR 10 | 0 |
| forwarded: `config_projection` 311, `projection_bindings` 87, `projection_derivation` `:300-355`, `:413-438` (82), `actions_reconcile` `:428-445` (18), `expression_factory` `:482-541`, `:736-792` (117) | 615 | 615 | 0 | 0 |
| **total** | **3,181** | **1,218** | **985** | **978** |

Carried pin lines, about 1,274 + 1,218 = 2,490: under the guide. The plan's ~2,241 + 2,412 = 4,653 counted whole files
whose other halves are PRs 9-12's or dropped. Docs that come with PR 8 (`split.md` § ADRs and guidance):
`README.md` 113, `docs/configuration.md` 361, `docs/operations.md` 410.

## 2. Pin probe (local commands; scratch copy)

- `go test -count=1 -race -cpu 1 -run
  '^(TestDefaultPortsResolve|TestCreateRuleProcessor|TestHealthAndDataFlowAreRaceFree|
  TestRuleLifecycle|TestInitializeStateTracker|TestRuleProcessorSchema|TestRuleProcessor_DebugStatus|TestStatus_|
  TestConfig_DebounceDelayMs|TestStartupWait|TestFactoryAppliesStartupWaitBudget|TestGraphStateContract|
  TestRuleReadinessCompletion|TestRuleRuntimeCompletion|TestRuleStopDeadline|TestRuleMessageCacheOneGuard|
  TestRuleManagedWatcherSpawn)' ./processor/rule/`: ok. The same with `-count=5 -cpu 1 -shuffle=on`: ok; `-v` counts 48
  top-level passes, seed 1796023646037401000.
- Lifecycle suite at the pin: `go test -tags integration -race -cpu 1 -run '^(TestIntegration_RuleStandardLifecycle|
  TestIntegration_Factory|TestIntegration_MultipleFactoryTypes)' ./processor/rule/`: all pass (the pin's own
  `lifecycletest`; main's suite was not run against the pin).
- Test text: `time.Sleep` 1 (`lifecycle_runtime_test.go:225`, dropped with the message cache); `t.Skip` 1
  (`status_test.go:352`, dropped); build tag `integration` only (`factory_integration_test.go`,
  `lifecycle_integration_test.go`).
- Context in the carried production files: no `context.Context` field (`processor.go:1376`, `:1398` are parameters);
  `context.Background|TODO|WithoutCancel`: 0; one private `cancel context.CancelFunc` for the run context (PR 8 has no
  run context, § 3). Nil defaults: `factory.go:167` — `logger = slog.Default()`; `processor.go:320`.
- Behaviour cited later: P1, the pin's `Start` logs and continues when the state bucket fails (`processor.go:906` —
  `rp.logger.Warn("Failed to initialize state tracker, stateful rules will be disabled", "error", err)`), so it runs
  with no evaluator. P2, a rule `CreateRuleFromDefinition` refuses is skipped (`rule_loader.go:232` — `continue //
  Skip invalid rules but continue loading others`). P3, disabled rules never reach the evaluator
  (`rule_loader.go:186` — `rp.logger.Debug("Skipping disabled rule", "rule_id", def.ID)`). Read, not run.

## 3. Category 1: the claimed gap

- "No rule processor exists": `git grep -n 'func Register' -- processor/rule`: 0; `service/doc.go:293` — `// No rule
  processor is in this tree yet, so today the call has no effect.`
- "Nothing creates `RULE_STATE`": `git grep -n 'RULE_STATE' -- '*.go' ':!*_test.go'`: 0; not in
  `graph/kvcatalog/kvcatalog.go:160-195`; no `graph.Bucket*` constant (`graph/constants.go`).
- "Nothing builds the executor": `newActionExecutor` (`executor.go:46`) has test callers only; nor the KV writer
  (`kv_writer.go:37`) or triple writer (`triple_writer.go:45`).
- "`rule.action.capped` is undeclared": `fire_test.go:783` asserts `RequireDeclaredPredicate` fails; the integration
  test declares it (`evaluate_integration_test.go:427`). Framework predicates already exist, declared in `vocabulary`'s
  `init` (`vocabulary/lifecycle.go:16-26`, also `hierarchy.go:17`, `identity.go:10`, `labels.go:16`,
  `relationships.go:7`). PR 7's inventory § 7 ("no production code declares a framework predicate") missed them.
- "Nothing reads a message or watches entities": true; PRs 9 and 10. So nothing in PR 8 can feed an enabled rule.

## 4. Category 2: every current spelling

- **The handler set's settings:** `HandlerConfig` (`action.go:203-215`); `newHandlers` with contracts
  (`action.go:246`); the executor's matching checks (`executor.go:51-71`). One home; PR 8 fills it.
- **The pack's contracts:** `projectionContracts(defs, declared)` (`projection_contracts.go:66`); pin
  `prepareInitialRules` derives them at Initialize, Preflight and Start (`rule_loader.go:103-147`,
  `processor.go:455-460`, `:877`).
- **The lifecycle manager:** `LifecycleManager` (`lifecycle_substitution.go:34`); `executorDeps.lifecycle`
  (`executor.go:23`); `component.Dependencies` carries none (`component/dependencies.go:31-33`); pin
  `deps.LifecycleManager` (`factory.go:160`) and `SetLifecycleManager` (`processor.go:373`).
- **Product action types:** `NewHandlers(product, cfg)` (`action.go:236`); target shape's `RegisterWith(registry,
  Extensions{Handlers})` (target-shape `design.md:61-62`). Precedent for a product extension at registration:
  `RegisterWithEmbedder` (`processor/graph-embedding/component.go:230`).
- **Rule decode:** `DecodeDefinition` (`definition.go:94`); pin decodes `inline_rules` with `json.Unmarshal` into
  `[]Definition` (`config.go:24`) and rules files twice, array then object (`rule_loader.go:72-79`).
- **A record's key:** `stateKey` (`state_tracker.go:110`), `<rule ID>.<entity key>`; pin `buildStateKey`
  (`state_tracker.go:226-228`). No pack in either.
- **Lifecycle state:** pin's own machine (`processor.go:101-106`, `:848-1038`, `:1191-1244`); main's shell
  `component.Lifecycle` (`component/lifecycle_type.go:26`).
- **Failure counting:** executor `rule`/`action_failures_total{action_type,class}` (`fire.go:363-372`); pin
  processor `action_failures_total{action_type}` (`metrics.go:193-198`), not carried.
- **Strict config:** `component.SafeUnmarshal` (`component/validation.go:183`); graph-index decodes with
  `DisallowUnknownFields` (`processor/graph-index/component.go:112-113`).

## 5. Category 3: adjacent claims

- Open PRs (`gh pr list --state open --json number,title,isDraft,changedFiles,files`, 6): #812 (this claim, 0 files);
  Dependabot #760, #761 (nats.go), #763 (`go.mod`, `go.sum`), #762 (workflows), #764 (`package*.json`). No shared file:
  PR 8 adds no module. Merge order: none needed.
- Specs: `rule-definitions` (`:42-75` Load; `:76-100` the handler set); `rule-state` (`:10-27` key; `:39-59`
  deletion); `rule-firing` (`:155-179` cap report; `:210-226` save); `rule-pack-identity` (`:12-26`);
  `component-registration` (`:18-28`, `:58-66`, `:78-86`); `component-lifecycle`; `lifecycle-suite` (`:195-224`);
  `metric-registry` (`:12-24`, `:62-86`); `health-status`.
- Service seams already waiting: `service/rule_pack_bind.go:16-20` (`ProjectionBinder`), `:81-107`
  (`ConfigureRulePackMutations`); `service/component_manager.go:291` (rule-processor boot-failure wording);
  `service/component_manager_http.go:512` (`DebugStatusProvider` reader).
- Ledger: `docs/admission-ledger.yaml:5305` (`processor/rule`); doc rows `:5210`, `:5230`, `:5252`, `:5277`.
- Accepted commitments: split plan PR 8 corrections (`split.md:62-71`); "Proofs this plan changes" (drain re-proved
  by PRs 8 and 9, `design.md:103-106`); target shape § 2 (executor built once in `Start`; `SetPredicateReconciler`
  kept), "PRs 2, 8" (refused rule fails boot), "PR 8" (manager at registration; one constructor); PR 2 D1 (loader,
  `schema.go`, `status.go` moved here), D3 (PR 8 fails construction on a refusal), D7 (enabled cron refused); PR 3
  forward (bucket, row, ADR, cleanup, ADR-110 D7); PR 4 D3 and its notes 2.5 (set `executorDeps.triples` only when
  built); PR 5 § 14 (contracts once; manager sets the switch; owner-only rows); PR 6 D7 (unreadable metric), F2
  (status loses subjects); PR 7 forwards on #787.
- Consumer use: semboids `configs/flock.json:198-233` keys `pack_id`, `rules_files` (3 array files),
  `enable_graph_integration: false`, `ports` (nats input `boids.zone.events`, nats output `boids.steering`). semteams
  `configs/flow-bootstrap.json` and `e2e-flow-bootstrap.json`: `pack_id`, `rules_files` (49, single objects),
  `inline_rules` (0), `enable_graph_integration: true`, `entity_watch_buckets`, `projection_contracts`, `ports`
  (kv-watch input, jetstream `agent_task` and nats-request outputs). Four dead keys: set by neither.

## 6. Category 4: who each name is for

| Name | Pin readers | Consumer readers | Basis |
| --- | --- | --- | --- |
| `Register` | `componentregistry` | semboids `componentregistry/register.go:34`, semteams `internal/runtimecatalog/components.go:36` | framework API; `component-registration` `:18-28` |
| New: `RegisterWith`, `Extensions{Handlers, LifecycleManager}` | — | semteams (`publish_agent`, manager), semboids (manager) | target shape § 2; `rule-processor` delta |
| `ProjectionBindings`, `PreflightProjectionMutations`, `SetPredicateReconciler` | `processor.go:443-486` | via `service.ConfigureRulePackMutations` | plumbing: `service/rule_pack_bind.go:16-20` |
| `DebugStatus` | `processor.go:1475` | — | `service/component_manager_http.go:512` |
| `DeclarePorts` | `factory.go:31` | — | precedent `processor/graph-embedding/component.go:253` |
| `Processor` (type) | `factory.go:109` (returned as `component.Discoverable`) | semteams test `cmd/semteams/rule_hot_reload_integration_test.go:66` (`*rulepkg.Processor`; PR 12's) | exported as every component's type is (graph-embedding's `Component`); D10's other option unexports it |
| `NewProcessor`, `NewProcessorWithMetrics`, `CreateRuleProcessor`, `NewConfig`, `Config.Validate`, `Status` | tests; `factory.go` | semteams test `cmd/semteams/rule_hot_reload_integration_test.go:68` (`NewConfig`, PR 12) | not carried exported (D10) |
| `Set*` setters, `Meta`, `GetRuleMetrics` | factory; tests | 0 | dropped (ruling item 6; no reader) |
| New: `graph.BucketRuleState` and its catalog row | — | operators | `rule-state` delta |
| New: `vocabulary.RuleActionCapped` | — | a product's rule | `rule-firing` delta |
| New: `semengine_rule_active_rules{pack_id}`, `semengine_rule_events_published_total{event_type}` | — | operators | `rule-processor` delta |

## 7. Category 5: problem shapes and nearest instances

- **A component on the shell with strict config and a port declarer:** `processor/graph-index/component.go:42`,
  `:105-120`.
- **A product extension at registration:** `RegisterWithEmbedder` (`processor/graph-embedding/component.go:230`).
- **An owner-only bucket acquired in `Start`:** `kvcatalog.EnsureCatalogBucket` (`graph/kvcatalog/kvcatalog.go:240`;
  callers `processor/graph-embedding/component.go:442`, `processor/graph-clustering/component.go:209`).
- **A framework predicate declared once:** `vocabulary/lifecycle.go:16-26`.
- **A once-only composition handoff:** `service/rule_pack_bind.go:81-107`.
- **Collectors on the injected registry:** `metric/registry.go:29`.

Adoption sweep: none establishes a reusable primitive.

## 8. Category 6: the pin's decision records

Searched: `grep -l -i -e 'processor/rule' -e 'rule-processor' -e 'rule processor' -e 'RULE_STATE' -e 'pack_id' -e
'PackID' docs/adr/*.md` over the pin's 85 records: 026, 028, 031, 039, 040, 041, 045, 046, 047, 048, 053, 054, 055,
056, 058, 060, 076, 079, 088, 094, 098, 102. Plus records by title on main (`ls docs/adr`).

- **ADR-108** (main), processor shell: D3 (a) no restart, (c) the shell computes Health and DataFlow, (d) config
  validated at construction, Initialize no I/O. Binding.
- **ADR-109** (main): D2, healthy is running and not stuck; ErrorCount never lowers Healthy. Binding.
- **ADR-113** (main): `Start` creates the one run context for continuing work; ended in `Stop`. Binding.
- **ADR-095** (main): one-shot lifecycle, retained failed-start cleanup. Binding (through `component.Lifecycle`).
- **ADR-094** (main): boot-only composition; live rule activation is PR 12's. Kept.
- **ADR-058** (main): rule processors are built at `configureAndCreateServices` (pin `:305`). Kept.
- **ADR-110** (main): D1, `update_kv` refuses owner-only buckets (`CheckGenericWrite`); D2 with Q1 ruled
  (2026-10-10, `:165`), every read-modify-write over an owner-only bucket uses one primitive. Binds `RULE_STATE`'s save
  once the row is owner-only.
- **ADR-111** (main): D2, record after the effect, one owner; Q2, the store per execution kind, open (`:184`).
- **ADR-102, ADR-104** (main): mints carry the deployment authority. The pin's refusal (`factory.go:124`) guarded
  trigger and run-scope mints, which are not carried (decision 1; Q15). Nothing in `processor/rule` mints
  (`git grep -n -i platform -- 'processor/rule/*.go' ':!*_test.go'`: `$entity.platform` substitution only).
- **ADR-112** (main): no statement here about nats.go timing.
- Later PRs: 079, 066, 083, 088 (PR 10); 031 (PR 11). Not ported: 076 decisions 1-3, 5 (decision 1); 039, 045, 046,
  053, 055, 056, 026, 028 (Q15 or agentic). 040, 054, 060, 098: name the processor in passing; not binding here.
  041 (PRs 1, 6, 7), 047 and 049 (PR 5), 048 (PR 3): carried and kept by those PRs; PR 8's files decide nothing they
  record.

## 9. Open issues against `processor/rule`

Queries: `gh issue list --state open --search "<q>" --limit 200` for `rule`, `processor`, `rule-processor`,
`RULE_STATE`, `pack_id`, `rule.Register`, `LifecycleManager`, `events_published`, `cooldown_active`, `rules_files`,
`inline_rules`, `ProjectionBinder`, `message_cache`, `buffer_window_size`, `alert_cooldown_period`, `DebugStatus`,
`$state`, `"processor/rule"`. Kept:

- #787 (this PR; `Closes #787`).
- #788, #789, #790, #791 (PRs 9-12; receive § 14's forwards).
- #811: names `processor/rule/load.go` (§ 15).
- #196: names `processor/rule/processor.go:102` (lifecycleguard adoption); PR 8 adopts `component.Lifecycle`.
- #195: names `processor/rule` (natsfixture.Open); PR 8's integration tests use it.
- #68: does not name the package but applies (`metrics.go:74` — `ruleMetricsOnce sync.Once`).
- #350 (projection constraints; untouched); #703 (PR 14); #714 (PR 13); #704, #24, #9 (decisions, epics).
- #141 (`UpdateWithRetryRead` adoption list): does not name `RULE_STATE`; under D6(a) the save is a caller-fenced
  `Update`, not the retry, so `RULE_STATE` does not join it.
- Name the word, not the package: #730, #712, #110, #109, #635, #108, #802, #780, #779, #155, #554, #487, #798,
  #630, #502, #771, #806, #111, #750, #765, #641, #300, #477, #536, #270, #535, #734, #134, #285, #775, #781, #614.

## 10. Shape sweep (pin copy; dispositions are the design's)

1. **A second spelling.**
   - F1 `factory.go:59` — `if userConfig.Ports != nil {`: a field-by-field overlay beside `defaultConfig` and
     `UnmarshalJSON` (`config.go:107-148`). Optional; taken (D4).
   - F2 `rule_loader.go:72` — `if err := json.Unmarshal(data, &definitions); err != nil {` and `config.go:24` —
     `InlineRules []Definition`: not the one strict decode. Required [PR 2 D4, accepted] (D4).
   - F3 rules loaded at three call sites (`rule_loader.go:103`, `processor.go:458`, `:877`). Optional; taken (D5).
2. **A copied shell.** F4 `processor.go:101` — `lifecycleMu        sync.Mutex` and the state machine at `:848-1244`;
   Health and DataFlow copies `:488-546`. Required [AGENTS § 1, lifecycle state in `component.Lifecycle`; ADR-108]
   (D2).
3. **A layered interface with one implementation:** none carried (`graphEventPublisher`, decision 1;
   `ActionExecutorInterface`, PR 4; `HotReloadTarget`, PR 12).
4. **Exported surface with no reader.** F5 `processor.go:250` — `func NewProcessor(…`, `:255`
   `NewProcessorWithMetrics`, `factory.go:109` `CreateRuleProcessor`, `config.go:182` `NewConfig`, `status.go:6`
   `type Status struct {`. Optional (split plan); taken (D10). F6 setters `processor.go:347`, `:356`, `:365`, `:373`.
   Required [ruling item 6]. F7 `processor.go:412` — `func (rp *Processor) Meta() component.Metadata {`. Required
   [build]. F8 `processor.go:1443` — `func (rp *Processor) GetRuleMetrics() map[string]any {`: no reader. Required
   [surface audit (a)] (D9).
5. **Classification by error text:** none in the carried files (`grep -n 'strings.Contains(.*[Ee]rr'`: 0).

Also found:

- F9 `processor.go:906` (P1), with `:897`, `:916`, `:926`, `:935`, `:946`: logged degrades. Required [fail closed] for
  the state bucket (D6); the rest go with their PRs.
- F10 `rule_loader.go:232` (P2). Required [epic 9 ruling; PR 2 D3] (D5).
- F11 `metrics.go:74` `sync.Once` and `:209` — `registry.PrometheusRegistry().MustRegister(`. Required
  [`metric-registry`; #68] (D9).
- F12 `metrics.go:131` — `cooldownActive: prometheus.NewGaugeVec(…`, with `bufferSize`, `bufferExpiredTotal`: no
  writer. Required [surface audit (c)] (D9).
- F13 `metrics.go:159` — `activeRules: prometheus.NewGauge(…`, set per instance (`rule_loader.go:269`): through
  `RegisterOrGet` two packs share one gauge and the last write wins. Required [the binding move to `RegisterOrGet`
  creates it] (D9).
- F14 `publisher.go:58` — `…eventsPublishedTotal.WithLabelValues(subject, "action_publish").Inc()`: one series per
  subject, and a subject may be templated. Optional; taken (D9).
- F15 `processor.go:644` — `MaxBytes:    -1, // No size limit`: `RULE_STATE` made by hand, outside the catalog.
  Required [non-evictable bucket rule; PR 5 § 14] (D6).
- F16 `state_tracker.go:226-228` (pin), main `state_tracker.go:110`: one key space for all packs. Required
  [integrity] (D7).
- F17 `factory.go:124` — `if deps.Platform.Org == "" || deps.Platform.Platform == "" {`: guards mints not carried.
  Not carried (D10).
- F18 `factory.go:167` — `logger = slog.Default()`: a nil default. Not carried (PR 7 F12 precedent).
- F19 `config.go:234` — `Name: "control_commands", …`: a default output nothing writes to. Optional; taken (D4).
- F20 `config.go:66` — the `pack_id` doc names the graph-event identity (decision 1). Required [docs truthful] (D4).

## 11. Same-class collision table (`RULE_STATE` as a catalogued bucket)

| Dimension | Evidence |
| --- | --- |
| Semantic class | each rule's stored record per key: match, transition, firing state (`state_tracker.go:28-83`) |
| Owners | `StateTracker` (`state_tracker.go:85-93`); the evaluation (`evaluation.go:174-193`); pin processor `:637-655` |
| Catalogs | none (`kvcatalog.go:160-195`); `RULE_SCHEDULES` none (target shape § 4: not built) |
| Status | none today; the pin's `cooldown_active` had no writer |
| Lifecycle | records live until `DeleteAllForEntity` (`state_tracker.go:160`; caller PR 10); a removed rule's records stay |
| Ownership | one writer per key in a process (`keyed-dispatch`, PRs 9-10); every pack shares one key space (F16) |
| Readers | the evaluation; `$state.*` (`execution_context.go:226`); operators |
| Writers | `StateTracker.Set` (`state_tracker.go:142`, plain `Put`); a rule's `update_kv` today, since the bucket is uncatalogued (`kvcatalog.CheckGenericWrite`, `:308-321`) |
| Recovery | bootstrap re-evaluates against the record (ADR-111 D5); a lost save re-fires (rule-firing `:210-226`) |

## 12. Adopter seam inventory

Who carries it: semboids and semteams composition roots and their tests; any product registering the processor.

1. What they must know: (a) register through one call that takes the product's handlers and the lifecycle manager,
   so the manager must exist before registration (semboids builds it after its registry, `cmd/semboids/main.go:167`
   vs `:187`; semteams at `cmd/semteams/main.go:153` vs `:838`, called from `:181`); (b) `Dependencies.LifecycleManager`
   and `ToolRegistry` are gone (semboids `:200`, semteams `:207`, `:213`); (c) a pack with projection contracts needs
   `ConfigureRulePackMutations` before `StartAll`; (d) entity keys are refused until PR 10 (semteams); (e) nothing
   fires in PR 8; (f) semboids binds a runtime-control interface (`internal/api/controls.go:7-11`) on every boot
   (`cmd/semboids/main.go:407-409`) that only PR 12's methods satisfy.
2. If they do nothing: (a) a rule with a lifecycle action is refused at construction, naming the rule (semboids'
   `predator-cull`; `builtin.go:106-109`); a condition or `when` on `$entity.lifecycle.*` is not refused
   (`load.go:214-217`) and, with no manager, reads nothing (`lifecycle_substitution.go:133-136`), filed as #813; (b) a
   compile error; (c) `Start` fails naming the pack; (d) construction fails naming the key; (e) silent unless refused
   (D2); (f) construction fails "rule-processor does not implement application rule control"
   (`componentregistry/register.go:59-62`) until PR 12, not PR 9 as the plan says.
3. Where they find out: (a) boot error for a lifecycle action; nowhere for a lifecycle condition (#813;
   unreachable until PRs 9-10, D2); (b) compile error; (c) boot error; (d) boot error; (e) doc at best, unless
   refused; (f) boot error.
4. What they should have to know: nothing silent. The gap is (e): an enabled rule that nothing feeds. Items (a)-(d)
   are loud and named.

## 13. Intent check

No capability boundary moves. The processor is admitted with the package (Q15, D12).

## 14. What earlier PRs sent forward, and where it lands

- #787 (PR 7): (1) declare `rule.action.capped`: D8; (2) the registry and no key clash: D9; (3) `RULE_STATE`'s row
  holding `FireState`: D6; (4) `cooldown_active`: D9; (5) disabled rules: D5; (6) semteams' two evaluator tests
  (`test/contract/research_loop_budget_test.go:470-508`, `autoresearch_reply_integration_test.go:176`) drive entity
  evaluations: they move to PR 10 (#789), D11.
- PR 2: file loader, `schema.go`, `status.go` (D4, D5, D9); fail construction on a refusal (D5); `gojsonschema` or
  another check (D4). PR 3: bucket, row and ADR-110 D7 (D6, D7); the bucket ADR (amendment lines, design Open
  Questions); cleanup: deleting an entity's records is PR 10's, and reclaiming a removed rule's records is not decided
  here (ADR-111, #24). PR 4: publisher with port routing, the triple writer, the executor once in `Start`,
  `events_published` (D2, D9); semteams' four in-process action tests move to the processor (D11: PRs 9-10, as they need
  an input). PR 5: contracts once (D5); the manager's switch (D3); the KV writer (D2); its moved tests (§ 1); owner-only
  rows (D6); an empty literal `phase` at load (optional; not taken). PR 6: the unreadable metric (D9: to PR 9, the first
  caller of the match); status loses the subject list (D9). Split plan: drain proof with PR 9 (D2).

## 15. #811's placement

Issue #811 is a `Load` change (`load.go:164`, `:195-212`) with its own proving test, `TestLoadRefuses`. PR 8 does not
edit `load.go`. No consumer rule has a `$state.` condition (python over `configs/**/*.json`: 91 rules, 0). Its harm
needs an evaluation, which starts at PR 9. Where it belongs: its own quick change, landed before PR 9 or with it. It is
not PR 8's.
