# Design: rule-core-07-evaluator

Pin: SemStreams `8b99efe9`, `processor/rule/`. Inventory `inventory.md` (base 1f85b280), probe
`notes/inventory-probe.md`. Givens: target-shape § 3, § 4; rulings on PR #752 (items 3, 4, 7, 9, 10; addendum item
7); split decision 2; PR 3 D7, D8; PR 4 D3, D10; PR 5 § 14; ADR-111 Decisions 1-5 and Question 2; ADR-041. Spec delta:
`rule-state` (modified), `rule-firing` (new). Readers: a cross-provider judge first (task 1.2; #9 comment
7256403168).

PR 7 makes a loaded rule fire: one evaluation reads the rule's record for a key, decides the transition, applies the
gates, runs the list through the executor, and saves the record. Nothing starts a rule before PR 8; tests drive the
evaluator through production constructors. No lifecycle owner. Size: 561 production and 2,405 test pin lines carried
(2,966), 715 moved, 251 dropped (inventory § 1). One PR in three review units (task groups 2-4).

## Decisions

**D1. Scope: the fence and the lane leave PR 7 (owner decision; ruling item 4).** (a, recommended) carry
`stateful_evaluator.go` only. The fence's only callers are the entity watcher's (`entity_watcher.go:788-845`), and it
needs the watcher's `entitySnapshot` to compile: PR 10 justifies or replaces it. The lane's only submitters are the
runtime commands and cron (`processor.go:591`, `cron_scheduler.go:261`): it lands with the first of PRs 11 and 12 that
carries one. (b) carry both now, dead until PR 10/11. Without the fence, a redelivered entity revision is still
skipped by the record's durable guard (D2); only overlapping in-flight deliveries are not deduplicated, which is
PR 10's question.

**D2. One evaluation per rule and key.** Unexported. In: the loaded rule, the key (entity ID, or PR 9's message key),
the entity or message fields, the revision, bootstrap, `now`. It reads the record (`StateTracker.Get`); a revision at
or below the saved one (both above 0) changes nothing and runs nothing (pin `:155-162`, ADR-111 D4). It runs one match
with `$prev.*` and `$entity.lifecycle.*` filled (F1 gone; pin `:276-283`). A lifecycle lookup that fails other than
`lifecycle.ErrEntityNotFound` or `ErrEntityNotLifecycleManaged` fails the evaluation, nothing run or saved (F8). The
transition picks the list: entered on_enter, exited on_exit, matching with no change while_true; at bootstrap a saved
match that still matches, for a rule that opted in, is an entry running on_recovery, else on_enter (pin `:172-181`,
`:465-476`, ADR-111 D5). `last_transition` and `transition_at` are kept through evaluations without one (PR 3 D8;
F9). Handlers get a copy of the record, so nothing a handler does reaches what is saved (PR 3 D7); `ec.Lifecycle` is the
executor's manager (PR 5). `when` is matched with the firing's fields and context (F2). Kept: previous values only for
fields a transition condition names, every list's `when` included (F13); `$now` on the wall clock. Other option for
both: a general `$prev.<field>` (0 uses) and `$now` from `now`. Concurrent evaluations of one key promise nothing (the
last save wins); PRs 9 and 10 run one key at a time (`keyed-dispatch`). Proof: `TestEvaluatorTransitions`,
`TestEvaluatorStaleRevision`, `TestEvaluatorLifecycleLookup`, `TestHandlersGetRecordCopy`, the generated check (D9).

**D3. Cooldown (owner decision; #702).** Kept per rule and key in the record (`FiredAt`), stamped with `now` when a
list attempted at least one action. (a, recommended) inside the window the gates hold back what a match would fire:
a held entry is not recorded, so it fires at the first evaluation after the window that still matches; while_true does
not run; an exit is never held. A restart or reload inside the window does not reopen it. (b) the pin's way: the rule
counts as not matching inside the window, so a matching rule exits, runs on_exit, and runs on_enter again later (P1).
(c) freeze the record inside the window, exits included. semteams' one entity cooldown (`03b-synthesize…json`) gets a
window per plan. Proof: `TestCooldown` (two entities in one window both fire; held entry fires after),
`TestCooldownSurvivesRestart` (integration: a second evaluator over the same bucket).

**D4. `fire_every_n_events` (owner decision; split decision 2).** (a, recommended) counted per rule and key in the
record (`MatchCount`): each matching evaluation counts, and its list runs only when the count is a multiple of N; a
gated entry is recorded; an exit is not counted or gated. The count survives restart and reload (a change from
`definition.go:51-61`, whose doc follows). PRs 9 and 10 get the gate by calling the evaluator. (b) per rule across
keys: one counter that every key's evaluation must update, in memory (lost on restart, the #702 flaw) or a shared
compare-and-set record. 0 product uses. Proof: `TestFireEveryN` (N matches give N/N firings per key; keys apart).

**D5. The firing cap (owner decision; #702's question).** Each action's count per rule, cap key and key is taken before
it runs, so a failed attempt counts (P2; ADR-111 D3); at the cap it is skipped; `max_iterations: 0` is no cap; nil is
3 (`action_id.go:15`). (a, recommended) the count never resets, as the pin intends ("Counts persist across rule
entries/exits so the cap covers the entire match-cycle for an entity", `state_tracker.go:53-58`; P2): it is the bound on
enter/exit loops. Only an edit to the action (a new cap key) or deleting the entity's records (PR 10) starts it again.
semboids' steering hit it at the pin (inventory § 5) and opts out with `max_iterations: 0` or accepts it. (b) reset on
exit: the cap then bounds only while_true, not the loops it was built for. Proof: `TestFiringCap` (pin's
`action_maxiterations_test.go` cases).

**D6. A cap says so (owner decision; #702).** Each skip at the cap moves `semengine_rule_action_capped_total{rule_id,
action_type}` and logs a Warn naming rule, action key, key, count and cap. (a, recommended) the first skip for a rule,
action and entity also adds one statement to the entity, predicate `rule.action.capped`, its value naming the rule and
the cap key, through the executor's triple writer (source `rule_engine`); the record notes that it was written, so
later skips and restarts add none; a failed write is tried again at the next skip. This is ADR-111 Q2's ruled home: a
fact a rule matches on is a triple on the entity. Another rule watching that predicate on the entity fires. With triple
writes off (semboids) or a key that is not an entity ID, no statement is written: the metric and the Warn say why. The
predicate is declared by PR 8's registration (`vocabulary/namespace_authority.go:24-29`: a composition root
declares); PR 7's tests declare it as that registration will. (b) a field in the capped rule's own record, read as
`$state.*`: no graph write, but no other rule can read it. (c) a registered message on a framework subject: no graph
write, but a new subject, payload and input binding (PR 8, 9). Proof: `TestCapReported`, `TestCapFactFiresSecondRule`
(integration, graph-ingest).

**D7. Failed actions and deny (ruling item 7; #28).** A failed action is reported (Error log naming rule, type, key;
`semengine_rule_action_failures_total{action_type,class}`, class from `errs`) and the list goes on; the record is saved
as the evaluation left it, so the action is not run again for that transition. The evaluator retries nothing: a retry
is a handler's, only before its effect (ADR-111 D3; the triple writer's). A `*DenyVerdict` (`errors.As`) stops the
list: later actions do not run, no failure is counted, the record is saved (P3). The evaluation's result names each
action's outcome: run, failed (with the error), skipped (`when`, cap), not reached (deny). Other option: an error
classified transient leaves the record unsaved so a redelivery re-runs, which re-runs the list's other, completed
actions. Proof: `TestFailedActionContinues`, `TestDenyStopsList`.

**D8. Durability: the record after the actions (owner decision).** (a, recommended) the pin's order (ADR-111 D2, "no
claim"): actions, then one `Put` of the record holding the stamp and counts, under a context detached from the
caller's cancellation and bounded (pin `:247`, 3 s), so a stop mid-list still saves. A failed save is returned to the
caller, classified as the store's; nothing is kept in memory, so the next evaluation re-fires (P4). A crash between the
actions and the save is the same at-least-once window (ADR-111 D5). Declared, not hidden. (b) save the stamp and counts
before the actions: at-most-once, and a crash after the save loses the firing with no trace; it reverses ADR-111 D2
(Question 3 left it open). Proof: `TestEvaluatorSaveFailure` (integration: a handler deletes the bucket; the error
returns; the rerun fires again), `TestEvaluatorSavesWhenCancelled` (integration).

**D9. Proofs.** #25: `TestSemboidsPackFires` loads `testdata/semboids-zone-steering/*.json` with `NewHandlers` (no
product handler, lifecycle actions on) and fires each rule through the evaluator with matching message fields: five
publish to `boids.steering` with filled properties, `predator-cull` moves its boid to `culled` (a stand-in manager).
Generated check (ruling item 10, recommended): the pure step (record, match, bootstrap, revision, `now` → record,
list, outcomes) runs random histories against a reference model written from the `rule-firing` invariants, seed and
completed checks recorded; examples cover the store. Other option: examples only.

**D10. Surface and records (owner decision).** (a, recommended) the evaluator, its result and metrics are unexported;
`MatchState` gains `FiredAt`, `MatchCount`, `ActionIterations` and the reported-cap keys (contract line: `rule-state`).
Not carried: `StatefulEvaluator`, `NewStatefulEvaluator`, `Evaluation`, `ActionExecutorInterface`, the setters, the
logger default (F4, F5, F12). semteams' two contract tests move to PR 8's processor, as PR 4 D3 ruled. (b) export one
evaluator type and constructor. The registry: the evaluator takes `*metric.MetricsRegistry` and registers through
`RegisterOrGet`; PR 8 hands the component's; given none it registers nothing. ADRs: none ported; ADR-041 and ADR-111
D2-D5 kept; ADR-047's lifecycle fields kept as requirements (PR 5 D6). Changed from the pin: cooldown per key and
stored, holding entries (D3); every-N per key and stored (D4); a lookup failure fails the evaluation (D2); the cap fact
(D6). `state-tracking.md` comes over rewritten: no `RULE_STATE` TTL, no pair keys, the gates (F14).

## Adopters, issues, merge order, risks

From PR 8: semboids' steering actions keep stopping at 3 per boid unless set to `max_iterations: 0` (now with a metric
and, with graph writes, a fact); semteams' cooldown is per plan; its two tests drive the processor. This PR closes
issues #25, #28 and #702. Named, no closing keyword: issues #787-#791, #703, #704, #714, #24, #9, #196, #195, #141 and
issue #802. No overlapping PR. Risks: at-least-once on a lost save (D8); the record grows by one entry per action; a
message key that is a message ID makes cooldown, cap and every-N per message (PR 9).
