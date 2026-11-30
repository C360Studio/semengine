# Design: rule-core-07-evaluator

Pin: SemStreams `8b99efe9`, `processor/rule/`. Inventory `inventory.md` (base 1f85b280), probe
`notes/inventory-probe.md`. Givens: target-shape § 3, § 4; rulings on PR #752 (items 3, 4, 7, 9, 10; addendum item
7); split decision 2; PR 3 D7, D8; PR 4 D3, D10; PR 5 § 14; PR 6 D4, D6; ADR-111 Decisions 1-5 and Question 2;
ADR-041. Spec delta: `rule-state` and `rule-definitions` (modified), `rule-firing` (new). Readers: a cross-provider
judge first (task 1.2; #9 comment 7256403168).

PR 7 makes a loaded rule fire. No lifecycle owner. Nothing starts a rule before PR 8; tests drive the code through
production constructors. Size: 561 production and 2,405 test pin lines carried (2,966), 715 moved, 251 dropped
(inventory § 1). One PR in three review units (task groups 2-4).

## Fit to the target shape (§ 3, § 4; ruling item 3)

- **`FireState`** is the target's: `FiredAt` (cooldown), `MatchCount` (every-N), `ActionIterations` (the cap, by cap
  key), plus the cap keys already reported (D7), embedded in `MatchState`.
- **`fire(ctx, r, kind, st *FireState, ec, now) fireResult`** is the target's `Fire`, unexported, on the executor.
  It reads and writes only the `FireState` it is handed and no store; the caller loads and saves. It applies the gates
  in D3's order, then each action's `when` and cap, runs the action through `run` (`executor.go:74`), and stops on a
  deny. One change from the sketch: it takes the list's kind (entry, recovery, while_true, exit, cron) and picks the
  list from the rule, because the gates depend on the kind (D3). `fireResult` says whether a gate stopped the call
  (cooldown, every-N) and gives each action's outcome: ran, failed (with its error), skipped (`when`, cap), not
  reached (deny).
- **The evaluation** is the message and entity paths' caller (PRs 9, 10): it loads the record, finds the transition,
  calls `fire`, records what D3 says, and saves. **Cron** (PR 11) calls `fire` with kind cron, its per-rule
  `FireState` in the same record store: no transition, every-N and cooldown as below, `when` applied, no cap (a cap on
  a cron action is refused at load, target § 3). One function applies the gates and runs a list; cron keeps no copy
  (F3).

## Decisions

**D1. Scope: the fence and the lane leave PR 7 (owner decision; ruling item 4).** (a, recommended) carry
`stateful_evaluator.go` only (F6, F7). The fence's only callers are the entity watcher's
(`entity_watcher.go:788-845`), and it needs the watcher's `entitySnapshot` to compile: PR 10 (#789) justifies or
replaces it. Without it a redelivered revision is still skipped by the record's guard (D2); not covered are
overlapping in-flight deliveries and revision-0 deletions, which bypass that guard and which the fence dedupes
(`entity_evaluation_fence.go:211-227`). The lane's submitters are `UpdateWatchBuckets` (`entity_watcher.go:301-322`,
PR 10), cron (`cron_scheduler.go:261`, PR 11) and runtime config (`runtime_config.go:41`, PR 12): it lands with
whichever of PRs 10, 11, 12 lands first with one, and that PR's design answers item 4 for it. (b) carry both now, with
no caller.

**D2. The evaluation (message and entity paths).** In: the loaded rule, the key (entity ID, or PR 9's message key), the
entity or message fields, the revision, bootstrap, `now`. Bootstrap set is the admission: the caller sets it only on the
snapshot it admits for this key in this bootstrap pass, and limiting admissions to one per key and pass is the caller's.
A revision below the saved one (both above 0) changes nothing (pin `:155-162`, ADR-111 D4), and so does an equal one,
with one exception: an evaluation with bootstrap set, when the saved record says matching, the rule still matches and it
opted in to recovery, runs recovery (below). An equal revision delivered live, or at bootstrap without that saved match
or that opt-in, changes nothing. The pin skips every equal revision first (`stateful_evaluator.go:155-181`; P5), so a
restart over an unchanged entity never recovers. The evaluation cannot tell passes apart: a recovery that saves leaves
the record at the same revision and match, so a second admitted snapshot would recover again. The caller admits at most
one bootstrap snapshot per key and pass and hands any later delivery over as live; for entities that is PR 10's watcher
(at the pin `Bootstrap` holds until the watch's end-of-replay marker, `entity_watcher.go:502-533`; that a watch replays
a key only once is not promised here, so PR 10 states and proves it; forwarded to #789). If the recovery's save fails,
the error is returned and the record keeps its revision and match: the rest of the pass sees the key as live and does
not recover it again, its next matching update runs while_true, and the next restart recovers it again (at least once,
D9), the attempt's counts and stamp lost with the save (D6). An evaluation that fails before any action runs (a failed
lookup, F8, or a match error) changes nothing and its result says no action ran, so that rule evaluated again on the
same admitted snapshot recovers once. One snapshot drives several rules (pin `message_handler.go:263`, `:325-336`), so
snapshot admission stays once per entity key and pass, and a retry evaluates only the failed rule: PR 10's watcher
retries that rule alone on the admitted snapshot (it can do so within its original dispatch), only when the error is
classified transient, paced and bounded (a retry before the effect only for a typed transient result, ADR-111 D3). A
sibling rule that already attempted an effect stays consumed for the pass, including if its post-action save failed; the
evaluator needs no pass ledger. Any other failure, such as a token that cannot resolve, is logged once and that rule
sees the key as live, so its recovery waits for the next restart, as it does under a caller that never retries.
Forwarded to #789 with its proof: two opted-in rules A and B hold saved matches for one entity at revision 7; at
bootstrap A publishes, B's first lookup fails transiently and its second succeeds, and A and B each publish exactly
once. One match with
`$prev.*` and `$entity.lifecycle.*` filled (pin `:276-283`; F1). A lifecycle lookup that fails other than
`lifecycle.ErrEntityNotFound` or `ErrEntityNotLifecycleManaged` fails the evaluation, nothing run or saved (F8). Kind:
entered is entry, exited is exit, matching with no change is while_true; at bootstrap a saved match that still matches,
for a rule that opted in, is recovery, running on_recovery, else on_enter (pin `:172-181`, `:465-476`, ADR-111 D5).
`last_transition` and `transition_at` are kept through evaluations without one (PR 3 D8; F9). Handlers get a copy of the
record (PR 3 D7); `ec.Lifecycle` is the executor's manager (PR 5). `when` uses the firing's fields and context (F2).
Kept: previous values only for fields a transition condition names, in every list's `when` (F13); `$now` on the wall
clock. Other option for both: `$prev.<any field>` (0 uses) and `$now` from `now`. Concurrent evaluations of one key
promise nothing (the last save wins); PRs 9 and 10 run one key at a time (`keyed-dispatch`). Proof:
`TestEvaluatorTransitions`, `TestEvaluatorStaleRevision`, `TestEvaluatorLifecycleLookup` (a failed lookup at bootstrap,
then the same snapshot, recovers once), `TestHandlersGetRecordCopy`.

**D3. Gate order and what a stopped call saves.** Cooldown first: a held call changes no `FireState`. Then every-N: with
N above 1 the call adds one to `MatchCount` and runs its list only when the count is a multiple of N; with N at 0 or 1
the count stays as it is and every call runs, as at the pin (`message_handler.go:40-43`). Every entry and while_true
call counts, whether or not its list has actions. Then each action: `when`, then the cap (the count rises before it
runs), then the run. `FiredAt` becomes `now` when a call attempted at least one action, whatever the outcome; exits
never stamp.

| Kind | Cooldown | Every-N | `when` | Cap | Stamps |
| --- | --- | --- | --- | --- | --- |
| entry, while_true | held | counted, gated | yes | yes | yes |
| recovery | never | not counted | yes | yes | yes |
| exit | never | not counted | yes | yes | no |
| cron | held | counted, gated | yes | no | yes |

A call held by cooldown saves nothing: the record, `SourceRevision` included, stays as it was, so a replay of the same
revision after the window (a redelivery, or the bootstrap after a restart) evaluates the key again; a change condition
read after the window compares against the last saved `FieldValues`, since a held change was never acted on. When
every-N stops an entry, the evaluation does not record the entry: `IsMatching`, `LastTransition`, `TransitionAt`,
`Iteration` and `FieldValues` stay as they were, so the next matching evaluation is an entry again; it saves
`LastChecked`, `SourceRevision` and the `FireState`, so a replay of that revision is not counted twice. A while_true
stopped by every-N is recorded as usual. Nothing re-evaluates a key when a window ends: a held entry fires only when a
later update, a message or a replay of its revision evaluates the key. Proof: `TestFireGates` (each row),
`TestCooldown`, the generated check (D10).

**D4. Cooldown (owner decision; #702).** Per rule and key, read from the stored `FiredAt` (D3), so two entities no
longer share a window and a restart or reload inside it does not reopen it. (a, recommended) it holds back entries and
while_true; a held entry fires at the first evaluation after the window that still matches; an exit and a recovery are
never held, so a restart inside the window still runs on_recovery (ADR-111 D5's opt-in). (b) the pin's way: the rule
counts as not matching inside the window, so a matching rule exits, runs on_exit, then re-enters (P1); semteams records
this as a defect (`configs/rules/ops/01-run-terminal-observe.json:60`, `cooldown_warning`). (c) recovery held like an
entry: lost, since the record already says matching and the next evaluation is while_true. semteams' one entity cooldown
(`research/03b-synthesize…json`) gets a window per plan. Proof: `TestCooldown` (two entities, held entry, exit not held,
a replay after the window fires), `TestRecoveryNotHeld`, `TestCooldownSurvivesRestart` (integration).

**D5. `fire_every_n_events` (owner decision; split decision 2).** Per rule and key in `MatchCount`, kept across
restart and reload (a change from `definition.go:51-61`, whose doc follows). (a, recommended) the count runs across a
key's entries and steady matches and never resets (exits and recovery are not counted, D3), so an entry or a
while_true fires on whichever match brings it to a multiple of N; a stopped entry is not recorded (D3), so the key keeps
trying to enter. A key that has never fired enters on its Nth match in a row; with N = 3, a key that entered at count
3, matched on to 5 and exited enters on its next match (6). semteams expects entries gated
(`01-run-terminal-observe.json:59`, `cadence_note`). (b) a gated entry is recorded as entered, so on_enter runs only
when an entry lands on a multiple of N, rarely. (c) reset the count when the rule exits, so each entry takes N matches
in a row. (d) one count per rule across keys, in memory (lost on restart) or one record every key must update. 0
product uses. A message keyed by its own ID (pin `message_handler.go:433-446`) is one evaluation per key: every-N above
1 never fires, cooldown never holds, the cap never binds. The evaluation cannot tell a message ID from an entity key;
PR 9 owns the message key and must make these gates hold on it, refuse them, or declare it (forwarded to #788). PRs 9
and 10 add no gate of their own: they call the evaluation, which supersedes the split plan's "gates the actions on the
message/entity path" corrections (`split.md:77`, `:86`; forwarded to #788, #789). Proof: `TestFireEveryN` (N = 3: the
3rd of three matches fires on_enter; the count carries across an exit; N = 1 counts nothing; keys apart).

**D6. The firing cap (owner decision; #702's question).** Counted before the run, so a failed attempt counts (P2, F11;
ADR-111 D3); at the cap the action is skipped; `max_iterations: 0` is no cap; nil is 3 (`action_id.go:15`). (a,
recommended) the count never resets, as the pin intends (`state_tracker.go:53-58`, "Counts persist across rule
entries/exits so the cap covers the entire match-cycle for an entity"; P2): it bounds enter/exit loops. Only an edit (a
new cap key) or deleting the entity's records (PR 10) starts it again. semboids' steering hit it at the pin (§ 5 of the
inventory) and opts out with 0 or keeps the stop. The cap bounds the attempts the saved record counts: at a cap of 3
with two attempts saved, a third action's effect followed by a lost save can run again: at the next evaluation after a
failed save, or after the restart that follows a crash (D9); the cap fact's fixed tuple makes its own repeat harmless
(D7). (b) reset on exit: then it bounds only while_true. Proof: `TestFiringCap` (the pin's
`action_maxiterations_test.go` cases).

**D7. A cap says so (owner decision; #702).** Each skip at the cap moves `semengine_rule_action_capped_total{rule_id,
action_type}` and logs a Warn naming rule, cap key, key, count and cap. (a, recommended) the first skip for a rule, cap
key and entity also adds one statement `rule.action.capped`, its object `<rule ID>:<cap key>` (a rule ID holds no `:`),
through the executor's triple writer (`triple_writer.go:60`, source `rule_engine`); the record notes it, so later skips
and restarts add none. A failed write is logged at Error naming rule, cap key, key and error, counted in
`semengine_rule_action_failures_total{action_type="cap_fact",class}` (D8), and tried again at the next skip, so a
predicate the composition never declared (`triple_writer.go:153-155`) fails loudly at every skip. A repeat after a lost
save adds nothing, since graph-ingest drops an append whose six-field tuple it holds and the timestamp is not one of
them (`processor/graph-ingest/metrics.go:218-224`). Why here: ADR-111 Q2 rules that a fact a rule matches on is a triple
on the entity. #702 puts graph-ingest, the mutation protocol and `ENTITY_STATES` out of scope; none changes: the fact is
a rule's append like any `add_triple`. Another rule watching the predicate on the entity fires. Not written, and the
Warn says why: triple writes off (semboids), or a key that is not an entity ID. Kept, declared: an edited action's old
statement stays, naming a cap key no action has. The predicate is the first one the framework declares: PR 8's
registration declares it (`vocabulary/namespace_authority.go:24-29`), forwarded to #787; PR 7's tests declare it as that
will. (b) a field in the capped rule's own record, read as `$state.*`: no graph write, but no other rule can read it.
(c) a registered message on a framework subject: no graph write, but a new subject, payload and input (PRs 8, 9). Proof:
`TestCapReported` (a refused write logged and counted at each skip), `TestCapFactFiresSecondRule` (integration,
graph-ingest).

**D8. Failed actions, guards and deny (ruling item 7; #28; F10; PR 6 forwards).** A failed action is logged at Error
naming rule, type and key, every time, and counted in `semengine_rule_action_failures_total{action_type,class}` (class
from `errs`); the list goes on; the record is saved as the evaluation left it, so the action is not run again for that
transition. The evaluation retries nothing: a retry is a handler's, only before its effect (ADR-111 D3). A `when` that
cannot be evaluated is a failed action, not a skip (pin: a Warn and a skip, F10); an absent required field in a `when`
is an ordinary no match (PR 6 D4). A match error is returned to the caller, not logged here, so PRs 9 and 10 log it
once. `Load` refuses a `when` field or value its rule's path can never fill, as for conditions (PR 6 D6); 0 of 7
product `when` guards (all `$state.iteration`). A `*DenyVerdict` (`errors.As`) stops the list: later actions do not
run, no failure is counted, the record is saved (P3). Other option: a transient failure leaves the record unsaved so a
redelivery reruns the list, its completed actions included. Proof: `TestFailedActionContinues`,
`TestWhenErrorIsFailure`, `TestDenyStopsList`, a `TestLoadRefuses` case.

**D9. Durability: the record after the actions (owner decision).** (a, recommended) the pin's order (ADR-111 D2):
actions, then one `Put` of the record holding the stamp and counts, under a context detached from the caller's
cancellation and bounded (pin `:247`, 3 s). A failed save is returned, classified as the store's; nothing is kept in
memory, so the next evaluation re-fires (P4). A crash before the save is the same at-least-once window (ADR-111 D5).
(b) save the stamp and counts first: at-most-once, and a crash after the save loses the firing with no trace; it
reverses ADR-111 D2 (Question 3 left it open). Proof: `TestEvaluatorSaveFailure`, `TestEvaluatorSavesWhenCancelled`.

**D10. Proofs.** #25: `TestSemboidsPackFires` loads `testdata/semboids-zone-steering/*.json` with `NewHandlers` (no
product handler, lifecycle actions on) and fires each of its seven rules with matching message fields: the six publish
rules publish once each to `boids.steering` with filled properties, and `predator-cull` moves its boid to `culled` (a
stand-in manager). Generated check (ruling item 10, recommended): `fire` and the evaluation's record step run random
histories (match, bootstrap, revision, `now`, kind) against a reference model written from D3's table and the
`rule-firing` requirements, seed and completed checks recorded; examples cover the store. Other option: examples only.

**D11. Surface and records (owner decision).** (a, recommended) `fire`, the evaluation, their results and metrics are
unexported; `MatchState` gains the embedded `FireState` (contract line: `rule-state`). Not carried: `StatefulEvaluator`,
`NewStatefulEvaluator`, `Evaluation`, `ActionExecutorInterface`, the setters, the logger default (F4, F5, F12).
semteams' two contract tests move to PR 8's processor, following PR 4 D3's precedent for its executor tests. (b) export
one evaluator type and constructor. The registry: the executor's metrics come from `*metric.MetricsRegistry` through
`RegisterOrGet`; PR 8 hands the component's; given none, it registers nothing. ADRs: none ported; ADR-041 and ADR-111
D2-D5 kept; ADR-047's lifecycle fields kept as requirements (PR 5 D6). Changed from the pin: an admitted bootstrap
snapshot at the saved revision recovers (D2); cooldown per key, stored, holding entries (D4); every-N per key, stored,
deferring entries (D5); a lookup failure or a broken `when` is a failure (D2, D8); the cap fact (D7).
`state-tracking.md` comes over rewritten: no `RULE_STATE` TTL, no pair keys, the gates (F14).

## Adopters, issues, merge order, risks

From PR 8: semboids' steering actions keep stopping at 3 per boid unless set to `max_iterations: 0` (now with a metric
and, with graph writes, a fact); semteams' cooldown is per plan; its two tests drive the processor. This PR closes
issues #25, #28 and #702. Named, no closing keyword: issues #787-#791, #703, #704, #714, #24, #9, #196, #195, #141 and
issue #802. No overlapping PR. Risks: at-least-once on a lost save (D9); the record grows by one entry per action; a
held entry waits for the next update or replay (D3); on a message keyed by its own ID every-N above 1 never fires and
cooldown and the cap never hold until PR 9 settles the key (D5).
