# Design: rule-core-08-processor

Pin: SemStreams `8b99efe9`, `processor/rule/`. Inventory `inventory.md` (base 3aeca344). Givens: split plan PR 8
corrections (`split.md:62-71`), target shape § 2 and "PRs 2, 8", PR 2 D1/D3/D7, PR 3-7 forwards (inventory § 14), the
six obligations on #787, ADR-108, 109, 113, 095, 094, 110 (Q1 ruled), 111. Readers: a cross-provider judge first (task
1.2; #9 comment 7256403168). Spec deltas: `rule-processor` (new), `rule-state`, `rule-firing` (modified).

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

**D3. Registration (owner decision; target shape § 2; `split.md:62`).** (a, recommended) `Register(registry)` and
`RegisterWith(registry, Extensions{Handlers, LifecycleManager})`, each one `Registry.Register(Registration)` with
schema and `DeclarePorts` (precedent `RegisterWithEmbedder`, `graph-embedding/component.go:230`). `RegisterWith`
copies the map and refuses at registration what `NewHandlers` refuses. A manager turns `HandlerConfig.LifecycleActions`
on; none leaves it off, so `Load` refuses a rule with a lifecycle action, naming it (`builtin.go:106-109`). A condition
or `when` on `$entity.lifecycle.*` is not refused (`load.go:214-217`) and, with no manager, reads nothing
(`lifecycle_substitution.go:133-136`): filed as #813; unreachable until PRs 9-10 admit enabled rules (D2). No
`component.Metadata`, no setters.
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
`TestConfigRefusesUnknownKeys` (each dead key, one PR 10 key, a misspelling), `TestDeclarePortsMatchesConstruction`. The
port declarer is pure (`component/registry.go:23-29`): it refuses what the raw configuration alone shows (keys,
`pack_id`, a null `projection_contracts`, trailing data, an input port) and reads no file.

**D5. Loading at construction (owner decision; ADR-108 D3d; PR 2 D3).** The factory reads files although
`component/registry.go:19` puts I/O in `Start`. PR 2 D3 has a refused rule fail construction, ADR-108 D3(d) checks
configuration once at construction, and a rules file is local configuration, not a connection. Construction refuses no
NATS client and a bad `pack_id`. It reads each rules file once: a `[` first means an array, each element with source
`<path>[<i>]`, else one object with source the path. Each `inline_rules[<i>]` has that source. All go through
`DecodeDefinition` (F2). It derives the contracts once (`projectionContracts`), builds the set (`newHandlers`) and
`Load`s every rule, disabled ones included. Only then does D2's no-input refusal run, so a broken rule is named for its
own refusal. The first refusal fails construction, naming rule, source, position and cause (F10).
`PreflightProjectionMutations` returns nil; construction did the work (F3). Disabled rules (#787 item 5): (a,
recommended) the processor keeps every loaded rule and hands its inputs only the enabled ones, as the pin does (P3);
status counts both. (b) the evaluation returns "nothing ran" for a disabled rule: one home for every caller but cron.
Proof: `TestConstructionLoadsOrRefuses`, `TestRulesFilesReadOnce`.

**D6. `RULE_STATE`'s row and its save (owner decision; PR 3, 5 forwards; ADR-110 D2 and Q1; #787 item 3).** A catalog
row `graph.BucketRuleState`: owner "rule processor", `ClassOperational`, `RetentionNoLifecycle`, `WriteOwnerOnly`,
`PostureOwnerCreates`, history 1. `RetentionNoLifecycle` strips a TTL or binding size found on the bucket at
acquisition or fails it, as every owned row does (`natsclient/kvspec.go:85-88`). `RetentionNoLifecycleStrict`
(`:92-104`) refuses instead and is kept for create-once identity. `Start` acquires the row with `EnsureCatalogBucket`;
`update_kv` is then refused on it (ADR-110 D1). The record keeps `FireState`.

- (a, recommended) a caller-fenced write. Ruled Q1 makes ADR-110 Decision 2 bind the evaluation's read-then-save.
  Decision 2 names `UpdateWithRetryRead` for a read-modify-write and `Update` for a caller-fenced write
  (`docs/adr/110-write-seam.md:86-92`). Consequences (`:193-194`) require a hand-rolled compare-and-set to say why.
  Why not the retry: the actions run between the read and the save, and a retry would decide again from a newer record
  that the actions never saw, without running them, so the save would no longer describe what ran. The save is `Update`
  at the revision the evaluation read, or `Create` when it read none. A record changed meanwhile is not written. The
  error matches `errs.ErrRevisionMismatch`, class invalid, and `natsclient.IsKVConflictError` holds for it. It is never
  transient, so PR 9's settlement does not redeliver and run the actions again. The other writer's record stands. One
  writer per key in a process (keyed dispatch) never meets this; a second process on the same pack is loud, not
  overwritten.
- (b) owner-only, keep the plain save: ADR-110 Q1 waived for this bucket (owner).
- (c) an open row: kept forever, but `update_kv` can rewrite caps and cooldowns.
- (d) no row, as at the pin (F15).

Proof: a `TestCheckGenericWrite` row, `TestStateTrackerRefusesChangedRecord`, `TestEvaluatorSaveFailure` still
passing, `TestStartFailsWithoutBucket` (the NATS connection closed between construction and `Start`, as when the
server goes away during boot).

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
(PR 6 D7) to PR 9, the first caller of `matchMessage` (`message_match.go:24`; its shortcut note at `:44`).

`GetRuleMetrics` goes, no reader (F8), and with it the per-rule subject list (PR 6 F2) and the `events_published` key.
`DebugStatus` returns `{rules_loaded, rules_enabled}`, both fixed at construction, and never waits on `Start` or `Stop`.
Proof: `TestMetricsTwoPacksOneRegistry` (both construct; one series each; executor keys once),
`TestNoGlobalRegistration`, `TestDebugStatus` (before `Start`, after `Start`, after `Stop`).

**D10. Surface (owner decision).** Exported: `Register`, `RegisterWith`, `Extensions`, `DeclarePorts`, `Processor`
(its methods are the shell's and the binder's). Unexported: the constructor (the split plan's optional finding: one,
called by the factory), the config and status types (F5). `SetPredicateReconciler` refuses nil, no contracts, a
second call and a call after `Start`. Not carried: setters, `Meta` (F6, F7), the platform refusal (F17; ADR-102/104
govern mints, none here), the logger default (F18). Other option: export `Config` and `NewConfig` (readers: tests;
semteams' hot-reload test is PR 12's).

**D11. Tests and forwards (owner decision; follows D2).** Carried and moved tests per inventory § 1, rewritten to the
harness rules on `natsfixture`. Three accepted commitments move with D2(a), as each needs an input:

- PR 4's four semteams action tests ("move to processor tests on NATS once PR 8 lands", archive
  `2026-11-28-rule-core-04-graph-actions/proposal.md:35`) and PR 7's two evaluator tests
  (`2026-11-30-rule-core-07-evaluator/proposal.md:54`; #787 item 6) drive the processor at PR 9 or 10 (#788, #789).
- PR 6 D7's metric per rule and payload type (`2026-11-27-rule-core-06-expression-rules/design.md:102`) goes to PR 9
  (D9).
- The drain proof goes to PR 9 (D2).

PR 3's bucket-ADR forward (`2026-11-26-rule-core-03-context/design.md:118`) is answered by amendment lines (Open
Questions). The semboids runtime-control gap goes to #788, #791 and the owner.

## Risks / Trade-offs

- PR 8's processor runs no rule, by design (D2).
- A lost save race is reported, not merged (D6a).
- D7 changes `rule-state`'s key requirement.
- D8 changes PR 7's accepted forward.
- Reclaiming a removed rule's records is not decided here (PR 3's cleanup forward): it stays with ADR-111's open
  reclaim question and #24. Deleting an entity's records is PR 10's.

## Migration Plan

semboids: create the lifecycle manager before registering, `RegisterWith` with it, drop `Dependencies.LifecycleManager`.
semteams: the same, plus `publish_agent` in `Handlers`, and keep `ConfigureRulePackMutations`. No stored-state
migration. Merge order: no overlapping PR. A #811 fix, if separate, touches `doc.go` too; whichever merges second merges
`origin/main`.

## Open Questions

- **semboids' runtime controls (owner).** It asserts three runtime-config methods on every boot, so it boots only from
  PR 12, not PR 9 as the plan says. Recommended: PR 9's design says so plainly, and semboids either keeps its controls
  until PR 12 or binds them only when present.
- **ADR records (owner; proposal bullet).** PR 3 forwarded a bucket ADR. Recommended: amendment lines on ADR-110 (the
  `RULE_STATE` row; Q1 binds its save; why a caller-fenced `Update`, D6) and ADR-111 (Question 2 answered for rule
  state, which `docs/adr/111-durable-execution-primitive.md:184` leaves to #24; reclaim stays there), not a new ADR.
  Other option: a new ADR for rule state.
