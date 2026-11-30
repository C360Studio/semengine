# Design: rule-core-08-processor

Pin: SemStreams `8b99efe9`, `processor/rule/`. Inventory `inventory.md` (base 3aeca344). Givens: split plan PR 8
corrections (`split.md:84-91`), target shape § 2 and "PRs 2, 8", PR 2 D1/D3/D7, PR 3-7 forwards (inventory § 14), the six
obligations on #787, ADR-108, 109, 113, 095, 094, 110 (Q1 ruled), 111. Readers: a cross-provider judge first
(task 1.2; #9 comment 7256403168). Spec deltas: `rule-processor` (new), `rule-state`, `rule-firing` (modified).

## Context

The package loads, checks and fires rules (PRs 1-7); nothing registers or starts them (inventory § 3). The pin's
processor is 1,683 lines, of which PR 8 ports the shell. The rest is message input (PR 9), the entity watch and
readiness (PR 10), cron (PR 11) and hot reload (PR 12), plus dropped surface (inventory § 1). The service manager
already waits for it: `ProjectionBinder` (`service/rule_pack_bind.go:16-20`), the boot-failure wording
(`service/component_manager.go:291`) and the debug status reader (`component_manager_http.go:512`).

## Goals / Non-Goals

Goals: registration, strict config, construction-time loading, the shell's `Start`/`Stop`, the `RULE_STATE` row, the
executor built once, metrics, status, docs. Non-goals: any input (PRs 9, 10), cron (11), hot reload and the runtime
config surface (12), #811 (inventory § 15), the owner lane (first submitter, PR 7 D1).

## Decisions

**D1. One PR, three review units (owner decision).** Carried pin lines about 1,274 production and 1,218 test (≈2,490;
inventory § 1), under the guide. The plan's 4,653 counted whole files. (a, recommended) one PR: unit A config,
registration, loading (tasks 2); unit B the bucket, key, save, lifecycle, executor and binder (3); unit C metrics,
status, predicate, docs (4). (b) 8a (config, registration, loading; no `Start`) and 8b (the rest): two designs, and an
8a processor that cannot start. Blast radius: `processor/rule` only either way.

**D2. Before any input exists (owner decision).** (a, recommended) refuse what cannot run. Construction refuses an
input port, naming port and kind, and an enabled expression rule, naming rule and source and saying no input feeds it
yet. This is PR 2 D7's shape for enabled cron rules. Disabled rules load. A processor holding only disabled rules
behaves as follows:

- `Initialize` is the shell's (no I/O).
- `Start` refuses as the shell does (ADR-095, ADR-108). It also refuses, before any I/O, a pack with projection
  contracts and no reconciler. Then it acquires `RULE_STATE` (D6), builds the publisher, KV writer, triple writer (only
  with graph integration on) and executor once, and is running.
- It holds no subscription, no goroutine and no run context; ADR-113's run context is for continuing work, and there
  is none. Ending the Start context stops nothing.
- Health is the shell's with no stuck state. DataFlow is zero.
- An error acquiring the bucket fails `Start`, holding nothing (the pin logged and ran on, P1).
- `Stop` returns nil, a repeat is a no-op, and a second `Start` is refused.

At PR 9: message ports and enabled message rules are admitted; `Start` creates the run context and the consumers;
`Stop` drains them before ending it. At PR 10 the same holds for entity rules, with Health's stuck states.

(b) load enabled rules and refuse only input ports: they never fire, and only a doc says so (adopter seam item e).
(c) accept input ports and never subscribe: silent. (d) move `Register` to PR 9: it changes the approved plan's row 8.
Drain proof: PR 8 has no consumer. The whole ordering proof moves to PR 9 (#788) through `Start` and `Stop`, with a
handler held mid-message. A test-only input here would be a back door. Proof: the lifecycle suite through an
`Observe` adapter (shared failed-start check; cleanup cannot fail), `TestConstructionRefusesWhatCannotRun`,
`TestStartRefusesContractsWithoutReconciler`, `TestStartFailsWithoutBucket`.

**D3. Registration (owner decision; target shape § 2; `split.md:84`).** (a, recommended) `Register(registry)` and
`RegisterWith(registry, Extensions{Handlers, LifecycleManager})`, each one `Registry.Register(Registration)` with
schema and `DeclarePorts` (precedent `RegisterWithEmbedder`, `graph-embedding/component.go:230`). `RegisterWith`
copies the map and refuses at registration what `NewHandlers` refuses. A manager turns `HandlerConfig.LifecycleActions`
on; none leaves it off, so `Load` refuses lifecycle actions naming the rule. No `component.Metadata`, no setters.
(b) a one-time setter for the manager after construction (ruling item 6 forbids setters). (c) a provider function,
which works until it is called early. Seam: semboids and semteams create the manager before registering (inventory
§ 12a). Proof: `TestRegisterWith`, `TestLifecycleRuleNeedsManager`.

**D4. Configuration (owner decision).** Keys: `pack_id` (required, `rulepack.ValidateID`), `ports`, `rules_files`,
`inline_rules` (raw elements), `enable_graph_integration`, `projection_contracts` (null refused; absent derives). One
strict decode onto the defaults (F1), unknown keys refused by name, data after the object refused. The four dead keys
are refused as unknown, and so are PR 10's (`entity_watch_buckets`, `debounce_delay_ms`, `startup_attempts`,
`startup_interval_ms`) until PR 10 adds them with their readers. Defaults: the `graph_mutations` output only. The
`control_commands` default goes (F19). The `pack_id` doc loses the graph-event identity (F20). The schema test checks
properties directly, so no new module. (b) accept PR 10's keys now, parsed and unread: phantom config. Proof:
`TestConfigRefusesUnknownKeys` (each dead key, one PR 10 key, a misspelling), `TestDeclarePortsMatchesConstruction`.

**D5. Loading at construction (owner decision; ADR-108 D3d; PR 2 D3).** Construction refuses no NATS client and a bad
`pack_id`. It reads each rules file once: a `[` first means an array, else one object. Each element goes through
`DecodeDefinition` with source the path, and each `inline_rules[<i>]` with that source (F2). It derives the contracts
once (`projectionContracts`), builds the set (`newHandlers`) and `Load`s every rule. The first refusal fails
construction, naming rule, source, position and cause (F10). `PreflightProjectionMutations` returns nil; construction
did the work (F3). Disabled rules (#787 item 5): (a, recommended) the processor keeps every loaded rule and hands its
inputs only the enabled ones, as the pin does (P3); status counts both. (b) the evaluation returns "nothing ran" for a
disabled rule: one home for every caller but cron. Proof: `TestConstructionLoadsOrRefuses`, `TestRulesFilesReadOnce`.

**D6. `RULE_STATE`'s row and its save (owner decision; PR 3, 5 forwards; ADR-110 Q1; #787 item 3).** A catalog row
`graph.BucketRuleState` with owner "rule processor", operational class, no lifecycle retention, owner-only, history 1.
`Start` acquires it with `EnsureCatalogBucket`. `update_kv` is then refused on it (ADR-110 D1). The record keeps
`FireState`.

- (a, recommended) Ruled Q1 binds the read-then-save. The save becomes a write at the revision the evaluation read: a
  create when it read none. A save that finds the record changed is not written and returns an error classified as a
  conflict. The actions have run; the other writer's record stands. With one writer per key (keyed dispatch) this
  never happens in one process. A second process on the same pack is loud instead of silently overwritten.
- (b) owner-only, keep the plain save: ADR-110 Q1 waived for this bucket (owner).
- (c) an open row: kept forever, but `update_kv` can rewrite caps and cooldowns.
- (d) no row, as at the pin (F15).

Issue #141 gains `RULE_STATE` under (a). Proof: `TestCheckGenericWrite` row, `TestStateTrackerRefusesChangedRecord`,
`TestEvaluatorSaveFailure` unchanged.

**D7. Records per pack (owner decision; F16).** (a, recommended) keys `<pack ID>.<rule ID>.<entity key>`. The tracker
is built with its pack, and `DeleteAllForEntity` deletes only its own pack's records. (b) refuse, at composition, two
enabled packs sharing a rule ID: one process only. (c) keep and declare. No record exists in production, and
deployments start fresh (owner, 2026-10-11). The cap statement's object `<rule ID>:<cap key>` stays (declared). Proof:
`TestStateTracker` (two packs, one rule ID).

**D8. The cap predicate (owner decision; #787 item 1).** (a, recommended) `vocabulary.RuleActionCapped`, declared in
`vocabulary`'s `init` beside the lifecycle predicates (`vocabulary/lifecycle.go:16-26`). `fire.go:100` uses it; nothing
for a program to call. (b) `Register` declares it, as PR 7's forward says: a second home for framework predicates, and
a program checking packs with `Load` alone never declares it. The `rule-firing` delta replaces the "undeclared"
scenario with a refused write. Proof: `TestCapPredicateDeclared`, `TestCapReported`.

**D9. Metrics and status (#787 items 2, 4; split corrections).** On the component's registry through
`RegisterOrGet`, none without one:

- `semengine_rule_active_rules{pack_id}`: enabled rules, set at `Start`, deleted at `Stop` (F13).
- `semengine_rule_events_published_total{event_type}`: `action_publish` per publish action sent. Not graph events
  (decision 1). PR 9 adds the rule-event notification kind (F14).

The executor gets the same registry. PR 8 registers nothing under `rule`/`action_failures_total` or
`action_capped_total`. Not carried:

- `cooldown_active`, `buffer_size`, `buffer_expired_total` (no writer, F12).
- `graph_event_rejections`, governance, foreign-firing, the pin's `action_failures_total` (not carried).
- `sync.Once` and `MustRegister` (F11; #68 site).

Moved with their writers: the seven message-path collectors (PR 9), debounce (PR 10), and the unreadable-payload metric
(PR 6 D7) to PR 9, the first caller of `matchMessage` (`message_match.go:44`).

`GetRuleMetrics` goes, no reader (F8), and with it the per-rule subject list (PR 6 F2) and the `events_published` key.
`DebugStatus` returns `{rules_loaded, rules_enabled}` and never waits on `Start` or `Stop`. Proof:
`TestMetricsTwoPacksOneRegistry` (both construct; one series each; executor keys once), `TestNoGlobalRegistration`,
`TestDebugStatus`.

**D10. Surface (owner decision).** Exported: `Register`, `RegisterWith`, `Extensions`, `DeclarePorts`, `Processor`
(its methods are the shell's and the binder's). Unexported: the constructor (the split plan's optional finding: one,
called by the factory), the config and status types (F5). `SetPredicateReconciler` refuses nil, no contracts, a
second call and a call after `Start`. Not carried: setters, `Meta` (F6, F7), the platform refusal (F17; ADR-102/104
govern mints, none here), the logger default (F18). Other option: export `Config` and `NewConfig` (readers: tests;
semteams' hot-reload test is PR 12's).

**D11. Tests and forwards.** Carried and moved tests per inventory § 1, rewritten to the harness rules on `natsfixture`.
semteams' two evaluator tests and four in-process action tests need an input; they drive the processor at PR 9 or 10
(#787 item 6 → #789, #788). The semboids runtime-control gap goes to #788 and #791 and to the owner (Open Questions).

## Risks / Trade-offs

- PR 8's processor runs no rule, by design (D2).
- A lost save race is reported, not merged (D6a).
- D7 changes `rule-state`'s key requirement.
- D8 changes PR 7's accepted forward.
- A removed rule's records are never reclaimed (ADR-111, open).

## Migration Plan

semboids: create the lifecycle manager before registering, `RegisterWith` with it, drop `Dependencies.LifecycleManager`.
semteams: the same, plus `publish_agent` in `Handlers`, and keep `ConfigureRulePackMutations`. No stored-state migration.
Merge order: no overlapping PR. A #811 fix, if separate, touches `doc.go` too; whichever merges second merges `origin/main`.

## Open Questions

- **semboids' runtime controls (owner).** It asserts three runtime-config methods on every boot, so it boots only from
  PR 12, not PR 9 as the plan says. Recommended: PR 9's design says so plainly, and semboids either keeps its controls
  until PR 12 or binds them only when present.
- **ADR records.** Recommended: amendment lines on ADR-110 (RULE_STATE row; Q1 binds its save) and ADR-111 (Q2
  answered for rule state), not a new ADR.
