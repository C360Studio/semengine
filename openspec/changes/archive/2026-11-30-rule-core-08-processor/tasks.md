# Tasks: rule-core-08-processor

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A, B,
C (task groups 2, 3, 4) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [x] 1.1 The inventory review passes, the design review passes; the
  owner fills `Approved-by:`, or under hold-my-beer a judge writes `Judged-by:`. Check: `task spec:queue` shows no hold.
- [x] 1.2 A cross-provider judge answers, before any code, "Are construction-time loading that refuses what no input
  can feed, the manager and product types at registration, an owner-only `RULE_STATE` row with a conflict-refusing
  save and per-pack keys, the executor built once in `Start` with no run context, and the drain proof moved to PR 9 the
  right shape for the processor's boot path, connection ownership and registration?" (`design.md` D2, D3, D5-D7),
  recording `Judged-by:` on PR #812 (owner ruling, #9 comment 7256403168), or the owner declines. Check: the comment URL.
  Done: Yes at 7d0772c3, codex (gpt-6.2-astra, high), PR #812 comment 7272585945.
- [x] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved. Check: `git log -1 origin/main`.
  Done: `origin/main` had not moved from 828ba237.

## 2. Unit A: configuration, registration, loading

- [x] 2.1 Re-measure inventory § 1's ranges on the pin and record them in `notes/2.1.md`. Premise: `inventory.md` § 1
  (estimates). Check: the note lists each file's carried, moved and dropped ranges.
  Done: `notes/2.1.md` at 2d5f6920 (totals match; `processor.go` reconcile check and `schema.go` ranges corrected).
- [x] 2.2 Tests first, each seen to fail first: `TestConfigRefusesUnknownKeys` (the four dead keys, `entity_watch_buckets`,
  a misspelling), `TestDeclarePortsMatchesConstruction`, `TestConstructionRefusesWhatCannotRun` (an input port; an
  enabled message rule; an enabled entity rule; a disabled one loads), `TestConstructionLoadsOrRefuses` (array file,
  object file, `inline_rules[1]` source named), `TestRulesFilesReadOnce` (pin `actions_reconcile_test.go:428-445`),
  `TestRegisterWith`, `TestLifecycleRuleNeedsManager`; the forwarded config and presence tests (inventory § 1); the
  binder's forwarded tests go to 3.3.
  Premises: `definition.go:94`, `load.go:65`, `action.go:236-246`, `projection_contracts.go:66`. Check: each failed
  against a stub (`notes/2.2.md`), then passes.
  Done: `processor/rule/processor_test.go` at 2d5f6920; each failed against the stub (`notes/2.2.md`) and passes in
  `task verify` at 2d5f6920; review fixes (typed nil manager, repeated keys) failed first too (`notes/2.2.md`).
- [x] 2.3 Config, factory, `Register`, `RegisterWith`, `Extensions`, `DeclarePorts`, the loader (design D3-D5, D10).
  Premises: pin `config.go:18-80`, `factory.go:14-170`, `rule_loader.go:56-147`; `component/registry.go:128`;
  `component/validation.go:183`. Check: 2.2 passes; `task verify`.
  Done: 2d5f6920; `task verify` ok on a clean tree at 2d5f6920 (local); choices in `notes/2.3.md`.
- [x] 2.4 Schema without a new module (D4). Premise: pin `schema.go:11-85`, `schema_test.go:1-59`, `:83-154`. Check:
  `TestRuleProcessorSchema` passes; `task tidy:check`.
  Done: `TestRuleProcessorSchema` and `task tidy:check` pass in `task verify` at 2d5f6920; `notes/2.4.md`.

## 3. Unit B: bucket, key, save, lifecycle, binder

- [x] 3.1 `graph.BucketRuleState` and its catalog row (D6). Premises: `graph/constants.go`, `graph/kvcatalog/kvcatalog.go:160-195`.
  Check: a `TestCheckGenericWrite` row refusing `RULE_STATE`; `TestKVCatalog_DeclaredPolicies` and
  `TestKVCatalog_EveryRowValidates` (`graph/kvcatalog/kvcatalog_test.go:111`, `:99`) cover the row.
  Done: 6155a2a2; the three tests and `TestConstructionRefusesRuleStateWrite` failed first (`notes/3.1.md`) and pass
  in `task verify` at 3614f8b6 (local, clean tree).
- [x] 3.2 Per-pack keys and the conflict-refusing save (D6a, D7). Premises: `state_tracker.go:93`, `:110`, `:122-176`;
  `evaluation.go:174-193`; `natsclient/kv.go:227`, `:250`. Check: `TestStateTracker` (two packs, one rule ID),
  `TestStateTrackerRefusesChangedRecord`, PR 7's evaluation tests pass.
  Done: 07eb7cc9; failing-first runs and mutation checks in `notes/3.2.md`; all pass, PR 7's included, in
  `task verify` at 3614f8b6 (local, clean tree).
- [x] 3.3 `Processor` on `component.Lifecycle`: `Start` (reconciler check, bucket, writers, executor once, triple writer
  assigned only when built), `Stop`, Health, DataFlow, binder methods (D2, D10). Premises: `component/lifecycle_type.go:26`;
  `executor.go:18-80`; `kv_writer.go:37`; `triple_writer.go:45`; pin `publisher.go:26-77`; `service/rule_pack_bind.go:16-20`;
  PR 4 `notes/2.5.md:20-24`. Check: the lifecycle suite (integration, `natsfixture.Open`), `TestStartRefusesContractsWithoutReconciler`,
  `TestStartFailsWithoutBucket` (connection closed between construction and `Start`), `TestSetPredicateReconciler`,
  `TestPublisherRoutesByPort`; the binder tests forwarded from pin `projection_bindings_test.go` and
  `projection_derivation_test.go:328-355`, `:413-438`, rewritten (`notes/2.2.md`); `task verify`.
  Done: b50b0af7; failing-first runs, mutation checks (one survivor; five NATS-only checks not run) and the forwarded
  binder tests in `notes/3.3.md`; `task verify` ok at 3614f8b6 (local, clean tree).

## 4. Unit C: metrics, status, predicate, docs

- [x] 4.1 Metrics and status (D9). Premises: `metric/registry.go:29`; `fire.go:348-376`; `component/discovery.go:76`.
  Check: `TestMetricsTwoPacksOneRegistry`, `TestNoGlobalRegistration`, `TestDebugStatus`.
  Done: c6eaeb69; each failed first (`notes/4.1.md`) and passes in `task verify` at c6eaeb69 (local, clean tree);
  the four NATS-only mutation checks, not run by the developer (permission refused), were run by the in-session
  reviewer in a copy outside the tree, all detections (`notes/4.1.md`).
- [x] 4.2 `vocabulary.RuleActionCapped` declared in `init`; `fire.go:100` uses it; tests stop declaring it (D8).
  Premises: `vocabulary/lifecycle.go:16-26`; `fire_test.go:783`; `evaluate_integration_test.go:427`. Check:
  `TestCapPredicateDeclared`, `TestCapReported` (refused write case).
  Done: 0a2be962; failing-first runs and mutation checks in `notes/4.2.md`; both pass in `task verify` at c6eaeb69
  (local, clean tree).
- [x] 4.3 Docs: `processor/rule/README.md`, `docs/configuration.md`, `docs/operations.md` rewritten from the pin to
  what exists; `processor/rule/docs/state-tracking.md` for D6-D8 (the key at `:44` and `:246`, the declared predicate
  at `:164-165`, the save at `:199`); `doc.go:112-116`; `service/doc.go:293`; `docs/repository-map.md:95`; ADR-110
  and ADR-111 amendment lines; ledger rows (`docs/admission-ledger.yaml:5305`, kvcatalog's, three doc rows). Check:
  `task docs:check`, `task ledger:diff -- processor/rule`.
  Done: `task docs:check` (0 issues in 0 files), `task ledger:diff -- processor/rule` (exit 0; the ledger rows for
  `processor/rule`, the graph row's `RULE_STATE` item, `vocabulary` and the three guides added), `task ledger:check`
  and `task spec:check` pass (local). The guides are `processor/rule/README.md`,
  `processor/rule/docs/configuration.md` and `operations.md`; the split plan's "ADRs and guidance" names those paths.
- [x] 4.4 Forwards, as comments: #788 (drain proof; message keys and ports admitted; unreadable metric; semteams'
  message-path tests; semboids needs PR 12's controls), #789 (entity rules admitted; semteams' two evaluator tests;
  PR 10's keys), #791 (semboids' controls), #68 and #196 (sites adopted). Check: comment URLs
  in the PR body.
  Done: #788 7277377203, #789 7277377715, #791 7277378326, #68 7277378736, #196 7277379214, listed in PR #812's body.

## 5. Land

- [x] 5.1 Sync `openspec/specs/rule-processor/`, `rule-state/`, `rule-firing/` and archive the change as the PR's last
  content commit. Check: `task spec:check`.
  Done: after Codex (gpt-6-astra, high) APPROVE at 416a98a0 (PR #812 comment 7280277860); `task spec:check` passes
  on the archive commit.
