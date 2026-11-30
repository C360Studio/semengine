# Inventory: rule-core-07-evaluator

base: 1f85b280074e4018a9ccf8fd2cbda66b338a19fb (claim commit on `claude/rule-core-07-evaluator`, an empty commit on
origin/main f6c7fa46; draft PR #810). Probe evidence: `notes/inventory-probe.md`. Pin copy: `git archive 8b99efe9` of
the local SemStreams clone, unpacked to a scratch directory (local only). Consumers read at their local heads, files
only: semteams c8571b341085c120bedd6b0a17e8ee2dfa8edfcc, semboids 37dbdb088438a2601c8556d012ab2c33bec85da2 (branch
`codex/migrate-semstreams-shared-pin`; its `go.mod` pins semstreams `8b99efe9c66a`).

Question: what PR 7 of the rule-core split carries ("`StatefulEvaluator`, entity evaluation fence, owner lane;
cooldown per rule and entity in stored state; firing cap with a metric and a readable fact", `archive/2026-11-25-
design-rule-core-split-plan/split.md` row 7), against the target-shape page (`archive/2026-11-25-design-rule-core-
target-shape/design.md` § 3 and § 4), the owner's rulings on PR #752 (comment 7162146299 items 3, 4, 7, 9, 10;
addendum 7162180652 item 7), split-plan decision 2 (`fire_every_n_events` gates the actions; PR 7 picks the count
scope), #25, #28, #702, and what PRs 1-6 sent forward (§ 13).

Track: `design` (modifies `rule-state` and `rule-definitions`, adds a capability). Lifecycle owner: none carried
(§ 1).

## 1. Size (measured, `wc -l` and `sed -n a,bp | wc -l` at the pin)

| Production file | Lines | Carried (rewritten) | Not carried here |
| --- | --- | --- | --- |
| `stateful_evaluator.go` | 561 | 561 | 0 |
| `entity_evaluation_fence.go` | 227 | 0 | 227 to PR 10 (its only callers, `entity_watcher.go:788-845`, `:915-984`) |
| `owner_lane.go` | 167 | 0 | 167 to its first submitter's PR (`processor.go:591` for `runtime_config.go:41`, `entity_watcher.go:318`; `cron_scheduler.go:261`) |
| **total** | **955** | **561** | **394** |

| Test file | Lines | Carried | Moved | Dropped |
| --- | --- | --- | --- | --- |
| `action_maxiterations_test.go` | 417 | `:1-238`, `:310-356` = 285 | 0 | `:239-309` map round trip, `:357-417` publish_agent loop cap (132) |
| `fire_every_n_events_test.go` | 384 | `:1-107` = 107 (per rule and entity) | `:108-182` gate-pass metric to PR 9; `:224-384` rule update, apply changes, helpers to PR 12 (236) | `:183-223` (41; PR 2 refuses a negative value, `load.go:92-93`) |
| `revision_tracking_test.go` | 163 | 0 | 163 to PR 10 (own-write skip, `processor.go:1594-1650`) | 0 |
| `state_cleanup_integration_test.go` | 95 | 0 | 95 to PR 10 (entity watcher deletion) | 0 |
| `stateful_evaluator_persist_test.go` | 96 | 96 | 0 | 0 |
| `stateful_evaluator_test.go` | 1,420 | 1,373 | 0 | `:169-215` pair rule (47; PR 3 D4) |
| `stateful_integration_test.go` | 94 | 94 (natsfixture) | 0 | 0 |
| `stateful_rule_test.go` | 274 | `:1-243` = 243 | 0 | `:244-274` pair key (31) |
| `action_failure_metrics_test.go` | 163 | 163 (sent by PR 4; product handler for publish_agent) | 0 | 0 |
| `expression_factory_test.go` `:364-407` | 44 | 44 (cooldown; sent by PR 6) | 0 | 0 |
| `owner_lane_test.go` | 82 | 0 | 82 with the lane | 0 |
| `entity_evaluation_fence_test.go` | 139 | 0 | 139 to PR 10 | 0 |
| **total** | **3,371** | **2,405** | **715** | **251** |

Carried pin lines: 561 + 2,405 = 2,966, under the guide. `processor/rule/docs/state-tracking.md` (357 doc lines) moves
here (split plan § Guidance).

## 2. Pin probe (commands and output in `notes/inventory-probe.md`)

- The pin's 62 PR 7 top-level tests pass under `-race -cpu 1` and five shuffled runs at one CPU (seed
  1796002032811918000). Test text: 0 `time.Sleep`, 0 skips; build tag `integration` on `stateful_integration_test.go`
  and `state_cleanup_integration_test.go` only. The moved `expression_factory_test.go:400` holds
  `time.Sleep(150 * time.Millisecond)` (PR 6 inventory), removed in the rewrite.
- P1 (cooldown gates the match): inside its cooldown `EvaluateEntityState` returns false for a matching entity; driven
  through the evaluator, transitions run `entered`, `exited`, `entered`: on_enter 2, on_exit 1. A matching rule exits
  and runs `on_exit` inside its own window, then re-enters after it.
- P2 (failed actions use the cap; the count never resets): an always-failing on_enter action over 5 entries executes
  3 times; the record holds `action_iterations` 3 and `iteration` 5. `TestActionMaxIterations_DefaultCapsAtThree`
  (passing) proves 3 firings in 5 enter/exit cycles.
- P3 (deny): list `a`, `deny`, `c`: `a` and `deny` run, `c` does not; `Evaluate` returns no error; the record is saved
  matching with counts for `a` and `deny`.
- P4 (save failure): a failing `Put` after the actions returns the error; the next evaluation enters again and on_enter
  runs a second time.
- Lifecycle suite: not run; nothing carried has `Start` or `Stop`.
- Context in carried production code: no `context.Context` field; `context.WithoutCancel`:
  `stateful_evaluator.go:247` — `persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx),
  statePersistTimeout)` (3 s, `:21`); `Background`/`TODO`: 0. Nil defaults: `:75-77` (logger).
- Test-side compile drift: carried tests build `Definition`/`Action` literals with pin fields (`Subject`, `Reason`) that
  main's `Action` lacks and `Load` refuses; they use `mockKVBucket` (a `jetstream.KeyValue` mock) where main's
  `StateTracker` takes a `natsclient.KVStore` (`state_tracker.go:65-66`); `mockActionExecutor` implements
  `ActionExecutorInterface`, not carried; `ActionTypeDeny`, `ActionTypePublishAgent` are not on main; `RelatedID` is
  gone (PR 3 D4).

## 3. Category 1: the claimed gap

- "Nothing fires a loaded rule": `actionExecutor.run` (`processor/rule/executor.go:74`) has test callers only
  (`git grep -n '\.run(ctx' -- processor/rule ':!*_test.go'`: 0).
- "Cooldown is not applied": `processor/rule/docs/syntax.md:230-231` — "Nothing in this repository applies it yet";
  `load.go:171-175` checks it as a duration only.
- "Every-N is not applied": `load.go:92-93` refuses a negative value; no other reader.
- "The cap is not applied": `action_id.go:15` — `const defaultActionMaxIterations = 3`; no reader outside the doc
  comment (`action.go:90`).
- "No cap metric or fact": pin `stateful_evaluator.go:410-418` (a Warn only); `git grep -n -i 'cap.*total\|capped' --
  processor/rule`: 0.
- "Deny does not stop a list yet": `deny.go:5-35` defines the verdict; no reader on main.
- "Lifecycle lookup errors are dropped": `matches.go:97-100` — `_ = populateLifecycleStateFields(ctx, lookup,
  state.ID, fields)` (shortcut).
- "`Load` does not check a `when` against its rule's path": `load.go:251-257` runs `checkConditionField` and
  `expression.Compile` on each `when`, not `checkConditionPath` (`:184-196`), which only conditions get (`:164`). PR 6
  left action guards to PR 7 (`archive/2026-11-27-rule-core-06-expression-rules/design.md:94`). The 7 product `when`
  guards all read `$state.iteration` (§ 5).

## 4. Category 2: every current spelling

- **The record key:** main `stateKey` (`state_tracker.go:83-92`), `<rule ID>.<entity key>`; `EntityKey` "an entity
  ID, or a message ID on the message path" (`state_tracker.go:31-33`). At the pin the message path keys by a
  GenericJSON payload's `entity_id` and otherwise by `msg.ID()` (`message_handler.go:433-446`), so a message whose
  payload is not GenericJSON, or carries no `entity_id`, is its own key: one evaluation per key. semboids' payloads
  carry `entity_id` (§ 5). Which key PR 9 uses is PR 9's.
- **The firing count:** pin `MatchState.ActionIterations` (`state_tracker.go:53-62`), written by the evaluator
  (`stateful_evaluator.go:192-195`, `:405-424`); its key is main's `capKey` (`action_id.go:27-42`). One home.
- **Cooldown:** pin in memory per rule (`expression_factory.go:28`, `:31`; checked `:161`, `:219`; stamped `:363` in
  `ExecuteEvents`, dropped by owner decision 1); cron's (`cron_scheduler.go:517`, PR 11); main has none.
- **Every-N:** pin in memory per rule (`message_handler.go:35-46`, gate `:195`), reset on rule update
  (`fire_every_n_events_test.go:224`); cron's (`cron_scheduler.go:491`); main's doc says per rule
  (`definition.go:51-61`).
- **The action loop:** pin `stateful_evaluator.go:368-452` and cron's (`cron_scheduler.go:608-640`, PR 11, ruling 3).
- **Transition detection:** main `state_tracker.go:69-78` (`detectTransition`); pin `stateful_evaluator.go:170`.
- **Previous field values:** pin `captureTransitionFields` (`:491-526`) scans on_enter, on_exit, while_true `when`
  but not on_recovery (`:504`); read back as `$prev.*` (`:225-227`, `:276-279`).
- **The stale-revision guard:** pin `:155-162` (durable, `SourceRevision`); the fence's in-memory watermark
  (`entity_evaluation_fence.go:211-227`), which also admits one revision-0 deletion per entity (`zeroDeleteProcessed`,
  `:215`, `:222-226`), where the record guard is bypassed at revision 0; the processor's own-write skip
  (`processor.go:1594-1650`, PR 10).
- **One match per firing:** main `matchEntity` (`matches.go:91`); pin evaluates a second time when a rule has a
  transition condition (`stateful_evaluator.go:168`, `:264-306`; PR 6 inventory F1).
- **Failure counting:** pin `action_failures_total{action_type}` (`metrics.go:193-198`, written `stateful_evaluator.go:447-449`).
- **A dead gauge:** pin `cooldown_active` (`metrics.go:131-135`) has no writer (`grep -n cooldownActive *.go`: the
  struct and registration only). PR 8's.

## 5. Category 3: adjacent claims

- Open PRs (`gh pr list --state open --json number,title,isDraft,files`, 6): #810 (this claim, 0 files); #760-#764
  Dependabot (`go.mod`/`go.sum`, `package*.json`, two workflows): no shared file. #761 bumps nats.go, under which the
  integration tests would run. Merge order: none needed.
- Specs: `rule-state` (`openspec/specs/rule-state/spec.md:10-25`, the record; `:27-35` keys); `rule-actions`
  (`:44-53` errors reach the caller intact; `:260-269` the deny verdict; `:74-85` outputs); `rule-matching` (`:55-67`
  firing and asking share one match); `rule-definitions` (`:158-172` the cap key); `metric-registry` (`:1-30`).
- Ledger: `docs/admission-ledger.yaml:5279` — `- source_path: processor/rule`; docs rows `:5210`, `:5230`, `:5251`.
- Accepted commitments: target-shape § 3 (one fire function applying every-N, cooldown, `when`, the cap; deny stops
  the list; `now` as an argument and no store, for the generated check), § 4 (`FireState` fields, record saved after
  the actions, per rule and entity, the restart rule); ruling item 3 (one fire path), item 4 (fence and lane justified
  or replaced; the lane lands with its first caller; the fence's test fields not carried), item 7 (failed action per
  ADR-111 Decision 3), item 9 (usage counts), item 10 (generated check or why not); split decision 2; PR 3 D7, D8; PR 4
  D3 (executor unexported; semteams' tests move to PR 8); PR 5 § 14 (`ec.Lifecycle` from the executor's manager).
- Consumer use (python over `configs/**/*.json`, `.worktrees` excluded): semteams 84 rules (48 entity, 36 message),
  123 actions: `cooldown` 1 entity rule (`configs/rules/research/03b-synthesize-when-all-gathers-complete.json`, 5s)
  and 1 cron rule (`10-scheduled-program-pulse.json`, PR 11); `fire_every_n_events` 0; `max_iterations` 6, all 0;
  `id` 12; `when` 7; `on_exit`, `while_true`, `on_recovery`, `rerun_on_recovery`, transition conditions: 0. semboids
  7 message rules, 7 on_enter actions, none of those keys. semboids keys its message state by GenericJSON
  `entity_id` (`internal/sim/component.go:645-652`, `:689-696`), so its cap is per boid.
- Consumer evidence: semboids `docs/migration/shared-pin/performance/results.md:209-211` — "All churn runs recorded
  `Action firing cap reached, skipping` for `predator-flee` publish actions, fired 3/cap 3, source
  `framework_default`". semteams `configs/rules/autoresearch/README.md:36-38` — the default cap "stalled a cap-five
  run at iteration four"; it opts out with `max_iterations: 0`. semteams
  `configs/rules/ops/01-run-terminal-observe.json:59-60` (`metadata.cadence_note`, `cooldown_warning`): its authors
  expected `fire_every_n_events` to gate on_enter and record that it does not, and that a per-rule cooldown "fires
  on_exit" when it suppresses a match.
- Consumer code: semteams `test/contract/autoresearch_reply_integration_test.go:47`, `:71`, `:176` and
  `research_loop_budget_test.go:474-508` call `NewStatefulEvaluator`, `Evaluation`, `Evaluate` (tests only).

## 6. Category 4: who each name is for

| Name | Pin readers | Consumer readers | Basis |
| --- | --- | --- | --- |
| `StatefulEvaluator`, `NewStatefulEvaluator`, `Evaluation`, `Evaluate` | `processor.go:745`, `message_handler.go:145`, `:329` | semteams tests (§ 5) | plumbing for PRs 9-11; PR 4 D3 precedent |
| `SetMetrics`, `SetLifecycleManager` | `processor.go:749`, `:755` | 0 | ruling item 6 (no setters) |
| `ActionExecutorInterface` | `:16`, `:28` | semteams test fakes (PR 4 inventory § 5) | the executor is unexported (PR 4 D3) |
| `Transition`, `DetectTransition` | evaluator | 0 | main has them unexported (`state_tracker.go:15`, `:69`) |
| New: `MatchState` firing fields | — | operators reading `RULE_STATE` | contract line: the `rule-state` delta |
| New: cap metric, failure metric | — | operators | contract line: the `rule-firing` delta |
| New: the cap fact's predicate | — | a product's rule | contract line: the `rule-firing` delta |

## 7. Category 5: problem shapes and nearest instances

- **A pure step driven by a reference model:** `processor/rule/matches_prop_test.go` (generated checks over the match).
- **Record after the effect, one writer `Put`:** pin `stateful_evaluator.go:238-255`; ADR-111 Decision 2.
- **A bounded detached durability write:** pin `:247`; architect contract "Detachment is terminal and bounded".
- **A fact a rule matches on, as a triple:** ADR-111 Decision 1 and Question 2 (ruled "(a) for anything a rule must
  match on"); `pkg/lifecycle` phase triples. No production code on main declares a framework predicate
  (`git grep -n 'vocabulary\.\(Register\|RegisterPack\)(' -- '*.go' ':!*_test.go'`: doc comments only);
  `vocabulary/namespace_authority.go:24-29` requires "a trusted composition-root or vocabulary package".
- **One key at a time:** `openspec/specs/keyed-dispatch/spec.md:10-12` (`internal/dispatch.KeyedPool`).
- **Collectors on the injected registry:** `metric/registry.go:29` (`RegisterOrGet`); e.g. `internal/cache/metrics.go:25`.

Adoption sweep: none establishes a reusable primitive.

## 8. Category 6: the pin's decision records

Searched: the carried files' references (`grep -o 'ADR-[0-9]\{3\}'`: ADR-041 1, ADR-047 1); every pin ADR for
`StatefulEvaluator|stateful_evaluator|MaxIterations|max_iterations|ActionIterations|cooldown|fire_every_n_events|
FireEveryN|ownerLane|evaluation fence|on_recovery|DenyVerdict|RULE_STATE` (028, 031, 036, 039, 041, 045).

- **ADR-041, unified condition evaluator** (`docs/adr/041-…md`, on main): one evaluator for rule conditions and `when`,
  with message fields (`:123`). Binding; kept.
- **ADR-047** (pin; not ported, PR 5 D6): `$entity.lifecycle.*` fields on the firing path (`stateful_evaluator.go:280`).
- **ADR-111** (main): Decision 2 (record after the effect, `:69-84`), Decision 3 (no retry after a possible effect;
  classified blockers, `:86-101`), Decision 4 (the `SourceRevision` guard, `:103-112`), Decision 5 (recovery opt-in;
  the crash window, `:114-129`), Question 2 (rule-matchable facts are triples, `:155-160`). Binding.
- **ADR-045, graph-search rule chain** (pin): per-action `MaxIterations` as loop bounds (`:270-271`, `:355`); uses the
  cap, governs agentic packs; not binding on the carried code.
- **ADR-039** (pin): deny short-circuits (`:83`, `:438`); governance, not ported (Q15); #28 keeps the stop.
- **ADR-031** (pin): cron every-N and cooldown (`:275`, `:308`): PR 11. **ADR-028** (`:73`) and **ADR-036** (`:324`)
  mention cooldowns and caps in passing: not binding.

## 9. Open issues against `processor/rule`

Queries: `gh issue list --state open --search "<q>" --limit 200` for `rule`, `cooldown`, `max_iterations`,
`fire_every_n_events`, `evaluator`, `StatefulEvaluator`, `RULE_STATE`, `owner lane`, `fence`, `DenyVerdict`,
`MatchState`, `state_tracker`, `firing cap`. Kept:

- #25, #28, #702 (retire here).
- #787, #788, #789, #790, #791 (PRs 8-12; receive § 13's forwards). #703 (deadline field, PR 14). #714 (skill, PR 13).
- #704 (closed-loop decision; names the cap). #24 (durable execution epic). #9 (epic; ruling 7256403168).
- #196, #195 (adoption lists; this PR's integration tests use `natsfixture.Open`). #141 (`UpdateWithRetryRead`;
  `RULE_STATE` stays one-writer `Put`, ADR-111 Decision 2). #350 (projection constraints; untouched).
- #802 (`lifecycle.Manager.Create` double phase): not touched; #25's test uses a stand-in manager.
- Name the word, not the package: #730, #712, #110, #109, #635, #108, #780, #779, #155, #554, #614, #84, #803, #284,
  #535, #134, #734, #665, #776, #60, #484, #300, #775, #683, #576, #765, #111, #502, #477, #68.

## 10. Shape sweep (pin copy)

Each finding ends with its disposition under Bounded port scope: required, with its basis, or optional, with why.

1. **A second spelling.**
   - F1: `stateful_evaluator.go:168` — `currentlyMatching := e.reEvaluateTransitions(ctx, ev.Rule, ev.EntityID,
     ev.Entity, prevState, ev.CurrentlyMatching)`: a second match beside the caller's. Optional (inherited); taken,
     since PR 7 owns both matches and PR 6 left it here (design D2).
   - F2: `:550-555` — `ec := &ExecutionContext{ EntityID: resolvedID, Entity: entity, ...`: `when` builds its own
     context with no `State`, beside the firing's `ec` (`:210-218`). Optional; taken (design D2): the one context costs
     nothing and gives the Warn its rule ID.
   - F3: cooldown, every-N and the loop each spelt again in cron (§ 4). Required [ruling item 3]: cron calls the one
     fire function (design, Fit); PR 11 removes cron's copy.
2. **A copied shell:** none.
3. **A layered interface with one implementation:** F4: `:68` — `type ActionExecutorInterface interface {`, one
   production implementer. Required [PR 4 D3, the executor unexported]: not carried.
4. **Exported surface with no reader:** F5: `SetMetrics` `:52`, `SetLifecycleManager` `:61`. Required [ruling item
   6, no setters]: not carried. F6: `owner_lane.go`, `entity_evaluation_fence.go` have no caller among the files
   carried here (§ 1). Required [ruling item 4, the lane lands with its first caller]: moved (design D1). F7:
   `entity_evaluation_fence.go:31-34` — test seams `now`, `idleTTL`, `idleCapacity`. Required [ruling item 4; no back
   doors]: not carried, with the fence.
5. **Classification by error text:** none (`grep -n 'err.Error()\|strings.Contains(.*Error' stateful_evaluator.go`: 0).

Also found:

- F8, `:231` — `PopulateLifecycleStateFields(...)` result ignored. Required [fail closed; PR 3 forward]: a failed
  lookup fails the evaluation (design D2).
- F9, `:202` — `TransitionAt: time.Now()` overwritten every evaluation. Required [PR 3 D8, accepted]: kept through
  evaluations without a transition (design D2).
- F10, `:381-388` — a `when` error skips the action with a Warn only. Required [fail closed: a silent skip on a
  carried path, 7 product `when` guards]: a failed action, counted (design D8).
- F11, `:405-424` — the count is taken before the action runs (P2). Kept, not a defect [ADR-111 D3: a failed attempt
  may have had its effect] (design D6).
- F12, `:75-77` — `if logger == nil { logger = slog.Default() }`. Required [no nil defaults]: not carried (design
  D11).
- F13, `:504` — `captureTransitionFields` skips on_recovery's `when`. Optional; taken (design D2): one list missing
  from a scan is a second spelling of "every list".
- F14, `docs/state-tracking.md:169-177`, `:230-239` — documents a `TTL` on `RULE_STATE`, against the non-evictable
  bucket rule; `:349` — "No conditional action execution within a transition", false since `when`. Required [docs
  truthful; the bucket rule]: rewritten (task 5.2).

## 11. Same-class collision table (per rule and entity firing state; the cap fact)

| Dimension | Evidence |
| --- | --- |
| Semantic class | when a rule last fired for a key, how many matches it has seen, how often each action ran, and that an action was capped |
| Owners | `MatchState` in `RULE_STATE` (`state_tracker.go:28-54`); pin in-memory cooldown and every-N (§ 4, not carried); cron's `RULE_SCHEDULES` (target-shape § 4: none) |
| Catalogs | `RULE_STATE` not in `graph/kvcatalog` (PR 5 inventory § 11); its row is PR 8's |
| Status | pin `cooldown_active` (no writer); `action_failures_total`; none for caps |
| Lifecycle | the record lives until `DeleteAllForEntity` (`state_tracker.go:133-148`; caller PR 10); nothing expires it |
| Ownership | one writer per key (ADR-111 Decision 2); same-key work in order through `keyed-dispatch` (PRs 9, 10) |
| Readers | the evaluator; `$state.*` (`execution_context.go:229`); operators |
| Writers | the evaluator only; the cap fact through the executor's triple writer (source `rule_engine`) |
| Recovery | bootstrap re-evaluates against the saved record (ADR-111 Decision 5); a lost save re-fires (P4) |

## 12. Adopter seam inventory

Who carries it: semboids (7 message rules), semteams (84 rules; two contract tests on the pin evaluator), from PR 8.

1. What they must know: (a) each action fires at most 3 times per rule, action and entity, ever, unless it sets
   `max_iterations: 0` or a number; (b) cooldown is per entity; (c) every-N counts per entity.
2. If they do nothing: (a) semboids' steering stops for a boid after its third zone entry (it does at the pin,
   § 5) and semteams' runs stall at the cap (README); (b), (c): 0 product uses besides one entity rule.
3. Where they find out: at the pin, a Warn line only.
4. What they should have to know: nothing silent. The gap: (a) is a default only the author can judge; the framework
   can make the stop observable, not decide intent.

## 13. Intent check

No capability boundary moves; the fence and the lane move between PRs of the same package (ruling item 4).

## 14. What earlier PRs sent forward, and where it lands

- PR 1: a general previous-value field, for the owner. PR 3: the record's writer keeping `last_transition` and
  `transition_at`; `FireState`; a copy of the records to handlers (D7); `$now`'s clock; the `when` context with no
  `State`; the lifecycle lookup error; its lifecycle tests. PR 4: `Fire` with the rule ID; item 7; the deny stop;
  `action_failure_metrics_test.go`; the triple time. PR 5: `ec.Lifecycle` from the executor's manager; `RULE_STATE`'s
  owner-only row when its creator lands (PR 8: PR 7 creates no bucket). PR 6: cooldown, every-N, cap; one match with
  `$prev.*` (F1); the firing path's lookup failure; the cooldown test; how often an evaluation error is logged.
