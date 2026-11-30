# Tasks: rule-core-07-evaluator

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Each unit
(A, B, C: task groups 2, 3, 4) ends at a local clean-tree `task verify` pass and is a stop for review.

## 1. Design

- [ ] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`.
  Hold: OPEN-Q proposal awaits owner approval
- [ ] 1.2 A cross-provider judge answers, before any code, "Are a record saved after the actions with a bounded
  detached save, cooldown held per entity with held entries deferred, a never-resetting cap whose first skip writes a
  `rule.action.capped` triple, and a fence and lane moved to their first callers, the right shape for durable rule
  firing?" (`design.md` D1, D3, D5, D6, D8), recording `Judged-by:` on PR #810 (owner ruling, #9 comment 7256403168),
  or the owner declines that read.
- [ ] 1.3 Start implementation once 1.1 and 1.2 are done; merge `origin/main` into this branch first if it moved.

## 2. Unit A: the record and the step

- [ ] 2.1 Tests first, each seen to fail first: `TestEvaluatorTransitions` (pin `stateful_rule_test.go:1-243`,
  `stateful_evaluator_test.go:18-168`, `:216-490`, `:525-1116`, actions decoded from JSON, a product stand-in handler
  in a `NewHandlers` set), `TestEvaluatorStaleRevision` (`:1117-1318`), `TestCooldown` (two entities, held entry,
  exit not held; `expression_factory_test.go:364-407` rewritten without sleep), `TestFireEveryN`
  (`fire_every_n_events_test.go:1-107` per key), `TestEvaluatorLifecycleLookup` (not-found leaves fields absent; any
  other error fails, nothing saved), `TestHandlersGetRecordCopy`; the generated check `TestFiringStepModel` (D9),
  seed and completed checks recorded, its assertions shown to run; reasons in `notes/2.1.md`.
- [ ] 2.2 `MatchState` gains `FiredAt`, `MatchCount`, `ActionIterations` and the reported-cap keys
  (`state_tracker.go:28-54`); `TestStateTrackerRoundTrip` covers them.
- [ ] 2.3 The pure step (D2-D4): revision guard, one match with `$prev.*` and lifecycle fields (`matches.go:91-119`
  takes them; the shortcut at `:97-100` goes), transition, recovery, cooldown, every-N, `when` with the firing's
  context; previous values captured for every list's `when`.

## 3. Unit B: firing a list

- [ ] 3.1 Tests first: `TestFiringCap` (pin `action_maxiterations_test.go:51-238`, `:310-356`), `TestCapReported`
  (metric per skip; one statement once; none with writes off, Warn naming why), `TestFailedActionContinues` (pin
  `stateful_evaluator_test.go:1383-1420`, `action_failure_metrics_test.go`, product stand-ins), `TestDenyStopsList`
  (`:1337-1382`); `task mutate:check` on the cap comparison, the deny stop and the once-only fact, recorded in
  `notes/2.1.md`.
- [ ] 3.2 The list runner (D5-D7) over `actionExecutor.run` (`executor.go:74`); the two counters through
  `metric.RegisterOrGet` on the given registry, none registered without one; the fact through the executor's triple
  writer.

## 4. Unit C: the evaluator over the store

- [ ] 4.1 Tests first, integration on the package's shared NATS server (`natsfixture.Open`):
  `TestEvaluatorSavesAfterActions` (pin `stateful_integration_test.go`), `TestEvaluatorSavesWhenCancelled` (pin
  `stateful_evaluator_persist_test.go`), `TestEvaluatorSaveFailure` (a handler deletes the bucket; error returned;
  the rerun fires again), `TestCooldownSurvivesRestart` (a second evaluator, same bucket), `TestCapFactFiresSecondRule`
  (graph-ingest; the predicate declared by the test); unit `TestSemboidsPackFires` (#25) and
  `TestEvaluatorConcurrentKeys` (`-race`).
- [ ] 4.2 The evaluator (D2, D8): read, step, run, one bounded detached save (`stateful_evaluator.go:247`), save
  error returned; lifecycle manager from the executor; no logger default, no setters.

## 5. Ledger, docs, PR body

- [ ] 5.1 Ledger: the `processor/rule` row (`docs/admission-ledger.yaml:5279`) adds what this PR carries and does not
  (inventory § 1; the fence to PR 10, the lane to its first submitter) and #702's, #28's and #25's items; a
  `processor/rule/docs/state-tracking.md` row. Keep the `scripts/cover-check.sh` floor. Check: `task ledger:check`,
  `task cover:check`.
- [ ] 5.2 Docs: `processor/rule/docs/state-tracking.md` from the pin, rewritten (F14; D3-D8; no pair keys);
  `syntax.md` Cooldown section (`:224-231`) and key table rows (`:85`, `:91`); `definition.go:51-61` doc (per key,
  kept); `doc.go`; the `processor/rule/` row of `docs/repository-map.md`. Check: `task docs:check`.
- [ ] 5.3 The PR body states the carried pin lines as `sed -n a,bp | wc -l` ranges and its adopter section: the cap
  never resets, failed attempts count, `max_iterations: 0` opts out (semboids' steering); cooldown and every-N per
  entity, stored; the cap metric and fact, and the predicate PR 8's registration declares; semteams' evaluator tests
  move to PR 8.
- [ ] 5.4 Forwards recorded as comments on #787 (the predicate declaration, the registry, `RULE_STATE`'s catalog row,
  the dead `cooldown_active` gauge), #788 (the message key scopes cooldown, cap and every-N), #789 (the fence),
  #790/#791 (the lane).

## 6. Land

- [ ] 6.1 Sync `openspec/specs/rule-state/` and `openspec/specs/rule-firing/` and archive the change as the PR's last
  content commit. Check: `task spec:check`.
