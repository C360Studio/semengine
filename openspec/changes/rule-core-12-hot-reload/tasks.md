# Tasks: rule-core-12-hot-reload

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A
and B (task groups 2 and 3) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [ ] 1.1 The design review passes; the owner fills `Approved-by:`, or under hold-my-beer a judge writes
  `Judged-by:`. Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval, including owner questions Q1-Q4
- [ ] 1.2 A cross-provider judge answers, before any code: "Is this the simplest correct design for live rule changes,
  and does it avoid being too clever: `Rules` and `ApplyRules` on the processor in place of the map methods and
  `HotReloadTarget` (D1); one whole-set check shared with construction and one switch to an immutable set that each
  delivery takes once, in place of the owner lane (D2, ruling item 4); cron entries added and removed on the running
  timer (D3); saved records kept by rule ID with no I/O in an apply (D4); status and a reloads counter (D5); a config
  manager that applies stored rules over file rules before the processor starts, then reads each changed name and
  never lists again, with no seeding and no debounce (D6); and no activation-fact bucket (D7)?" (`design.md` D1-D9),
  recording `Judged-by:` on PR #827 (owner ruling, #9 comment 7256403168), or the owner declines. Check: the comment
  URL.
- [ ] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved. Check: `git log -1 origin/main`.

## 2. Unit A: the processor's live set

- [ ] 2.1 Tests first, each seen to fail: `TestApplyRules` (generated, against a reference model; D2's refusals),
  `TestConstructionRefusesRepeatedID`, `TestApplyDuringEvaluation`, `TestApplyDuringStart`, `TestReloadKeepsRecords`,
  `TestHotAddedEntityRule`, `TestReloadMetrics`, `TestDebugStatus` (after an apply), and inside `testing/synctest`
  `TestApplyCronRules`. Premises: `processor.go:60-73`, `:165-243`, `:299-307`, `:335`, `:446-447`;
  `message_path.go:105-115`; `entity_input.go:158`, `:248`; `cron.go:58-90`; probes P6-P9. Check: each failed against
  the base or a stub (`notes/2.1.md`), then passes.
- [ ] 2.2 The immutable rule set, `Rules`, `ApplyRules`, the shared check (repeated ID included), the readers taking
  the set once, cron entries following the set, status and the reloads counter. Check: 2.1 passes; `task verify` on a
  clean tree.

## 3. Unit B: the config manager

- [ ] 3.1 Integration tests first, each seen to fail: `TestConfigManagerAppliesStoredRules`,
  `TestConfigManagerRefusedSet`, `TestConfigManagerLiveChange`, `TestConfigManagerReadRetry`,
  `TestSaveRuleRefusesWhatApplyWould`, a `Definition` round trip through `SaveRule` and `GetRule`, and
  `TestConfigManagerLifecycleSuite`. Premises: `config/key_family.go:83-85`, `:243-283`; pin
  `kv_config_integration.go:117-381`. Check: each failed against a stub (`notes/3.1.md`), then passes.
- [ ] 3.2 `ConfigManager` on `internal/lifecycleguard`: `Start` (one listing, apply, loop on its own run context), the
  pending-name loop with the one-second read retry, `Stop`, the CRUD methods, the one-pack shortcut marked. Check: 3.1
  passes; `task verify` on a clean tree.

## 4. Docs, ADR, ledger

- [ ] 4.1 `processor/rule/docs/examples.md`; the hot-reload sections of `configuration.md` and `operations.md`;
  `docs/boot.md` (the config manager between steps 8 and 10, `Stop` before `StopAll`); `README.md` and `doc.go`
  corrected. Check: `task docs:check`.
- [ ] 4.2 ADR-094's header: rule activation ported, D7 named as a decision not ported. Ledger: the `processor/rule` row
  (carried; F7-F13 dropped). Check: `task ledger:diff -- processor/rule docs/adr/094-boot-only-composition-and-observable-rule-activation.md`.

## 5. Close-out

- [ ] 5.1 Comments, each saying the work is implemented on this PR: #791 (what is implemented, with D8's consumer
  changes); #196 (the config manager adopts `internal/lifecycleguard`); #821 (hot reload no longer lists the family
  after `Start`; `ListRules` still does). Notes linked from a PR comment. Check: comment URLs in the PR body.
- [ ] 5.2 `implemented-by:` and `reviewed-by:` in the PR body after an approving review record at the head. Check:
  both lines in the PR body.
- [ ] 5.3 Archive the change and sync the specs in the final documents-only commit. Check: the archived change is under
  `openspec/changes/archive/` and `openspec/specs/rule-processor` and `openspec/specs/rule-config` contain the
  accepted deltas.

After the archive commit, run `task merge:check -- 827` at that head and record the result in a PR comment.
