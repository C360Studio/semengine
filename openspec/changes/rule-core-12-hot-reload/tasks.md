# Tasks: rule-core-12-hot-reload

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A and
B (task groups 2 and 3) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [ ] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes `Judged-by:`.
  Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits approval
- [x] 1.2 A cross-provider judge answers, before any code (round 3, after the judge's No at PR #827 comments 7323918934
  and 7324670927; round 1's rulings settle Q1-Q4): "Is this the simplest correct design for live rule changes, and does
  it avoid being too clever: `Rules` (a copy) and `ApplyRules` sharing construction's load, feed and existing
  duplicate-ID checks, one published set captured once per admitted delivery, no owner lane, apply refused once
  admission has closed (D1-D2); the first hot-added cron rule starting the timer, the overlap skip per rule ID across
  edits, obsolete callbacks admitting nothing, no record I/O (D3-D4); one reloads count per attempted activation (D5);
  `KeyFamily.WaitInitial`, whose boot check (the family's last sequence equal before the watch opens and after its
  marker, else startup fails) probes P13-P17 qualify, a config manager that waits for it, keeps the latest delivered
  bytes per member, applies before the processor starts and binds exactly one pack, with no per-change read, retry
  timer, debounce or re-list (D6); no activation bucket (D7); and the consumer migrations as D8 states them?"
  (`design.md` D1-D9), recording `Judged-by:` on PR #827 (owner ruling, #9 comment 7256403168), or the owner declines.
  Check: the comment URL.
  Done: the design judge answered Yes in round 3 at `5a86d616` (PR #827 comment 7324914056).
- [ ] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved. Check: `git log -1 origin/main`.

## 2. Unit A: the processor's live set

- [ ] 2.1 Tests first, each seen to fail: `TestApplyRules` (generated, against a reference model; D1-D2's refusals),
  `TestApplyRulesCopies`, `TestApplyDuringEvaluation`, `TestApplyBeforeStart`, `TestApplyAfterStopRefused`,
  `TestReloadKeepsRecords`, `TestHotAddedEntityRule`, `TestReloadMetrics`, `TestDebugStatus` (after an apply), and
  inside `testing/synctest` `TestApplyFirstCronRule` and `TestApplyCronReplaceWhileHeld`. Premises:
  `processor.go:60-73`, `:153`, `:165-243`, `:299-307`, `:335`, `:446-447`; `projection_contracts.go:76-81`, `:114-127`;
  `message_path.go:105-115`; `entity_input.go:158`, `:248`; `cron.go:47-150`; probes P6-P9. Check: each failed against
  the base or a stub (`notes/2.1.md`), then passes.
- [ ] 2.2 The published rule set, `Rules`, `ApplyRules`, the shared check, the readers capturing their rules once, cron
  entries following the set (timer started by the first cron rule, overlap per rule ID, obsolete callbacks inert),
  status and the reloads counter. Check: 2.1 passes; `task verify` on a clean tree.

## 3. Unit B: the family's initial set and the config manager

- [ ] 3.1 Integration tests first, each seen to fail: `TestKeyFamilyWaitInitialBacklogWitness` (P13),
  `TestKeyFamilyWaitInitialStableFamily`, `TestKeyFamilyWaitInitialEmpty`, `TestKeyFamilyWaitInitialWatchLost`,
  `TestConfigManagerAppliesStoredRules`, `TestConfigManagerRefusedInitialSet`,
  `TestConfigManagerRefusesAmbiguousSelection`, `TestConfigManagerLiveChange`, `TestConfigManagerInvalidMemberRetried`,
  `TestSaveRuleChecksTheDefinition`, a `Definition` round trip through `SaveRule` and `GetRule`, and
  `TestConfigManagerLifecycleSuite`. Premises: `config/key_family.go:42-52`, `:83-85`, `:243-283`;
  `config/manager.go:410-450`, `:503-527`; pin `kv_config_integration.go:117-381`; probes P13-P17. Check: each failed
  against the base or a stub (`notes/3.1.md`), then passes.
- [ ] 3.2 `WaitInitial` and its two last-sequence reads in `config`; `ConfigManager` on `internal/lifecycleguard`
  (`Start` waiting on `WaitInitial` and applying before the processor starts, the worker, `Stop`, the CRUD methods with
  the pin's signatures), the one-pack shortcut marked. Check: 3.1 passes; `task verify` on a clean tree.

## 4. Docs, ADR, ledger

- [ ] 4.1 `processor/rule/docs/examples.md`; the hot-reload sections of `configuration.md` and `operations.md`;
  `docs/boot.md` (the config manager between steps 8 and 10, `Stop` before the processor's, cleanup on a later boot
  failure); `config/README.md` and `config/doc.go` (`WaitInitial`, and the startup failure a concurrent rules write
  causes); `README.md` and `doc.go` corrected; the consumer migrations described as pending until qualified. Check:
  `task docs:check`.
- [ ] 4.2 ADR-094's header: whole-set hot activation ported; the receipt, per-revision outcomes, activation bucket and
  dependent status reads omitted (Q4); ADR-113's override kept. Ledger: the `processor/rule` and `config` rows
  (adaptations; F1-F13). Check: `task ledger:diff -- processor/rule config
  docs/adr/094-boot-only-composition-and-observable-rule-activation.md`.

## 5. Close-out

- [ ] 5.1 Comments, each saying the work is implemented on this PR: #791 (what is implemented, with D8's consumer
  changes); #196 (the config manager adopts `internal/lifecycleguard`); #821 (P10: the family watch's marker shows the
  same class of omission on History 5; the boot check `WaitInitial` uses). Notes linked from a PR comment. Check:
  comment URLs in the PR body.
- [ ] 5.2 `implemented-by:` and `reviewed-by:` in the PR body after an approving review record at the head. Check: both
  lines in the PR body.
- [ ] 5.3 Archive the change and sync the specs in the final documents-only commit. Check: the archived change is under
  `openspec/changes/archive/` and `openspec/specs/rule-processor`, `config-manager` and `rule-config` contain the
  accepted deltas.

After the archive commit, run `task merge:check -- 827` at that head and record the result in a PR comment.
