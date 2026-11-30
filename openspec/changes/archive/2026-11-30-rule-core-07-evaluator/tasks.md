# Tasks: rule-core-07-evaluator

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Each unit
(A, B, C: task groups 2, 3, 4) ends at a local clean-tree `task verify` pass and is a stop for review.

## 1. Design

- [x] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`, or under hold-my-beer
  a judge writes `Judged-by:`. Done: `Judged-by: codex (gpt-6.2-astra, high) sha256:d7812fb25954` (PR #810 comment
  7267235249), after the in-session INVENTORY PASS and DESIGN REVIEW PASS (claude opus).
- [x] 1.2 A cross-provider judge answers, before any code, "Are one fire function that takes the list's kind and its
  `FireState`, gates held entries without recording them, never holds exits or recovery, a record saved after the
  actions with a bounded detached save, a never-resetting cap whose first skip writes a `rule.action.capped` triple,
  and a fence and lane moved to their first callers, the right shape for durable rule firing?" (`design.md` Fit, D1,
  D3-D5, D7, D9), recording `Judged-by:` on PR #810 (owner ruling, #9 comment 7256403168), or the owner declines that
  read. Done: Yes at a1585877, codex (gpt-6.2-astra, high), PR #810 comment 7267134278, after No at 90e5d9f6
  (7266852098) and at 0f5d8226 (7267068010).
- [x] 1.3 Start implementation once 1.1 and 1.2 are done; merge `origin/main` into this branch first if it moved. Done:
  `origin/main` had not moved from f6c7fa46.

## 2. Unit A: the fire function

- [x] 2.1 Tests first, each seen to fail first: `TestFireGates` (each row of D3's table), `TestCooldown` (two entities;
  a held entry; an exit not held; a replay of a held revision after the window fires;
  `expression_factory_test.go:364-407` rewritten without sleep), `TestFireEveryN`
  (`fire_every_n_events_test.go:1-107` per key; the Nth match in a row enters; the count carries across an exit; N = 1
  counts nothing), `TestFiringCap` (pin `action_maxiterations_test.go:51-238`, `:310-356`), `TestCapReported` (metric
  per skip; one statement once; none with writes off, the Warn naming why; an undeclared predicate's refused write
  logged and counted as `cap_fact` at each skip), `TestFailedActionContinues` (pin
  `stateful_evaluator_test.go:1383-1420`, `action_failure_metrics_test.go`, product stand-ins),
  `TestWhenErrorIsFailure`, `TestDenyStopsList` (`:1337-1382`); actions decoded from JSON, product stand-in handlers in
  a `NewHandlers` set. Done at 17ccb834: each failed first against a stub `fire` (`notes/2.1.md`, "Seen to fail");
  `TestWhenErrorIsFailure` uses `length_eq` and an unresolved token, as `gt` on text never fails (`notes/2.1.md`, "For
  the architect").
- [x] 2.2 `FireState` embedded in `MatchState` (`state_tracker.go:28-54`): `FiredAt`, `MatchCount`,
  `ActionIterations`, the reported cap keys; `TestStateTrackerRoundTrip` covers them. Done at 17ccb834:
  `ReportedCaps`; `TestStateTrackerRoundTrip` (integration) passes, a hand mutation fails it (`notes/2.1.md`).
- [x] 2.3 `fire` on the executor (design Fit, D3, D6-D8) over `run` (`executor.go:74`): cooldown, every-N, `when`
  with the firing's context, cap, run, deny stop; the two counters through `metric.RegisterOrGet` on the given
  registry, none without one; the fact through the executor's triple writer. Done at 17ccb834 (`processor/rule/fire.go`).
- [x] 2.4 `task mutate:check` on the gate order, the cap comparison, the deny stop and the once-only fact; the generated
  check `TestFireModel` (D10) drives `fire` and the record step against a reference model written from D3 and the
  `rule-firing` requirements, seed and completed checks recorded, its assertions shown to run; results and reasons in
  `notes/2.1.md`. Done: `TestFireModel` at 17ccb834, and its sibling `TestRecordModel` for the record step at
  54fdc5e8, each with named witnesses before the generated run; seeds, completed checks and detections in
  `notes/2.1.md`, "Generated checks" and "Mutation checks".

## 3. Unit B: the evaluation's record step

- [x] 3.1 Tests first: `TestEvaluatorTransitions` (pin `stateful_rule_test.go:1-243`,
  `stateful_evaluator_test.go:18-168`, `:216-490`, `:525-1116`), `TestEvaluatorStaleRevision` (`:1117-1318`),
  `TestEvaluatorLifecycleLookup` (not found leaves the fields absent; any other error fails, nothing saved, no action
  reported run; the same bootstrap snapshot again recovers once), `TestHandlersGetRecordCopy`, an every-N-gated entry
  left unrecorded and a cooldown-held call saving nothing (D3); `TestLoadRefuses` gains a `when` its path can never
  fill. Done at 6ffafd23 and 54fdc5e8: each seen to fail first against a stub (`notes/3.1.md`, "Seen to fail"), plus
  `TestEvaluatorGatedCalls` for D3's two cases and a `TestNewActionExecutorRefuses` case for a counter registered
  with other labels; the bootstrap reading of a rule with no recovery list is for the architect (`notes/3.1.md`).
- [x] 3.2 The record step (D2, D3): revision guard with the admitted bootstrap exception, one match with `$prev.*` and
  lifecycle fields (`matches.go:91-119` takes them; the shortcut at `:97-100` goes), transition and kind, recovery, what
  a stopped call saves; previous values captured for every list's `when`. `loadAction` (`load.go:219-264`) applies the
  path check to `when`. Done at 54fdc5e8 (`processor/rule/evaluation.go`) and 6ffafd23 (`load.go`; a negative
  `cooldown` refused too); mutation detections in `notes/2.1.md`.

## 4. Unit C: the evaluation over the store

- [x] 4.1 Tests first, integration on the package's shared NATS server (`natsfixture.Open`):
  `TestEvaluatorSavesAfterActions` (pin `stateful_integration_test.go`), `TestEvaluatorSavesWhenCancelled` (pin
  `stateful_evaluator_persist_test.go`), `TestEvaluatorSaveFailure` (a handler deletes the bucket; the error returns;
  the test creates the bucket again and the rerun fires again; with a cap of 3 and two attempts saved, the third
  attempt's lost save lets it run again), `TestCooldownSurvivesRestart` (on_enter at revision 7, exit at 8; after a
  restart a new evaluator over the same bucket sees revision 9 matching inside the window and runs nothing, and on_enter
  runs after the window), `TestRecoveryNotHeld` (a rule with on_recovery saves a match at revision 7; a new evaluation
  over the same bucket, inside the cooldown, evaluates revision 7 as the admitted bootstrap snapshot and on_recovery
  runs once; controls: a live delivery of revision 7 and a bootstrap snapshot of revision 6 run nothing),
  `TestCapFactFiresSecondRule` (graph-ingest; the predicate declared by the test); unit `TestSemboidsPackFires` (#25)
  and `TestEvaluatorConcurrentKeys` (`-race`). Done at 8917bbac: each failed first against a stub `evaluate`, and
  `TestLoadRefuses`'s `$state.` guard cases (8abe7d13) before `checkGuardState`; the save ordering mutation-checked by
  hand with one survivor, the save's `Background` root (`notes/4.1.md`, "Seen to fail", "Mutation checks").
- [x] 4.2 The evaluation (D2, D9): read, record step, `fire`, one bounded detached save (`stateful_evaluator.go:247`),
  the save error returned; the lifecycle manager from the executor; no logger default, no setters. Done at 8917bbac
  (`processor/rule/evaluation.go`, `evaluate`); choices in `notes/4.1.md`.

## 5. Ledger, docs, PR body

- [x] 5.1 Ledger: the `processor/rule` row (`docs/admission-ledger.yaml:5279`) adds what this PR carries and does not
  (inventory § 1; the fence to PR 10, the lane to the first of PRs 10-12 with a submitter) and #702's, #28's and #25's
  items; a `processor/rule/docs/state-tracking.md` row. Keep the `scripts/cover-check.sh` floor. Check:
  `task ledger:check`, `task cover:check`. Done at 3108e03f: `task ledger:check` passes (the contract test, `1 carry
  entries match the pin`); `task cover:check` after a passing `task test:integration` on that tree: `cover: ok
  (threshold 80%)`, `processor/rule` 94.9% merged. The ledger row names the fence (PR 10) and the lane (the first of
  PRs 10-12 with a submitter) as not carried.
- [x] 5.2 Docs: `processor/rule/docs/state-tracking.md` from the pin, rewritten (F14; D3-D9; no pair keys);
  `syntax.md`'s Cooldown section (`:224-231`), its key table rows (`:85`, `:91`), the `when` path refusal and the
  refusal list (`:239-240`: a bad or negative `cooldown` is refused for every rule type);
  `definition.go:51-61`'s doc (per key, kept); `doc.go`; the `processor/rule/` row of `docs/repository-map.md`. Check:
  `task docs:check`. Done at 3d5418c1: `task docs:check` reports `Summary: 0 issues in 0 files` (1802 files linted).
- [x] 5.3 The PR body states the carried pin lines as `sed -n a,bp | wc -l` ranges and its adopter section: the cap
  never resets, failed attempts count, `max_iterations: 0` opts out (semboids' steering); cooldown and every-N per
  entity, stored; a held entry waits for the next update; the cap metric and fact, and the predicate PR 8's
  registration declares; a broken `when` is a counted failure; semteams' evaluator tests move to PR 8.
  Done: PR #810 body, sections "Carried pin lines" and "Adopters".
- [x] 5.4 Forwards, as comments: #787 (PR 8 declares `rule.action.capped`, the framework's first declared predicate,
  through the vocabulary namespace authority; hands the registry; `RULE_STATE`'s catalog row; the dead `cooldown_active`
  gauge); #788 (a message keyed by its own ID defeats every-N, cooldown and the cap: make them hold, refuse them, or
  declare it; no every-N gate of its own); #789 (the fence, with overlapping deliveries and revision-0 deletions, and
  ruling item 4; no every-N gate of its own; bootstrap set is the admission: the watcher admits at most one bootstrap
  snapshot per entity key and pass, hands later deliveries over as live, retries only a rule whose evaluation failed
  with no action run, alone on that admitted snapshot (it can do so within its original dispatch), only when the error
  is classified transient, paced and bounded, while a sibling that already attempted an effect stays consumed for the
  pass, its post-action save failed included; it states the SHALL in its spec delta and proves it with two rules A and B
  saved matching at revision 7, B's first lookup failing transiently and its second succeeding, A and B each publishing
  exactly once; the lane if `UpdateWatchBuckets` lands first); #790, #791 (the lane, if first, and item 4 for it). Done:
  #787 comment 7269712001, #788 7269712430, #789 7269712789, #790 7269713490, #791 7269713989; they also carry the
  disabled-rule note (#787, #791), the permanent lifecycle failure (#789) and cron's `when` path check (#790).

## 6. Land

- [x] 6.1 Sync `openspec/specs/rule-state/`, `rule-definitions/` and `rule-firing/` and archive the change as the PR's
  last content commit. Check: `task spec:check`.
