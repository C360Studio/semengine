# Tasks: rule-metrics-pack-id

One pull request, #1131. Premises are at `main` `be825038`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `TestMetricsTwoPacksOneRegistry` (`processor/rule/processor_metrics_integration_test.go:80`): two packs that
  each hold a rule with the same ID skip an action at its cap, fail an action and publish on one registry, and each of
  the three metrics has one series per pack with that pack's own count. Check: seen to fail before 1.2 and 1.3.
- [x] 1.2 The two action counters carry `pack_id` (`processor/rule/fire.go:354-369`, written at `:279`, `:297` and
  `:328`). `executorDeps` (`processor/rule/executor.go:19`) carries the pack, set where `Start` builds it
  (`processor/rule/processor.go:378`). Check: 1.1, and the counter assertions of `fire_test.go`, `fire_prop_test.go`,
  `evaluate_test.go` and `evaluate_integration_test.go` name the pack.
- [x] 1.3 The publish counter carries `pack_id` (`processor/rule/metrics.go:79-85`), and its two series exist at 0 for
  each pack once the processor is built (`metrics.go:217-219`, called at `processor.go:175`). Check: 1.1.
- [x] 1.4 Each of the five label values shown able to fail the tests with `task mutate:check`. Check: the verdicts in
  `notes/1.md`.
- [x] 1.5 Documents: `processor/rule/docs/operations.md:128-130,137-140`,
  `processor/rule/docs/state-tracking.md:169,182`, `processor/rule/MIGRATION.md` (a v0.1.0-alpha.22 section) and the
  `processor/rule` row of `docs/admission-ledger.yaml` (`:5680`, `:5713`). Check: `task docs:check`, and a search for
  the three names finds no old label set outside archived changes, this change, the MIGRATION table and
  `openspec/specs`, which the archive updates.
- [x] 1.6 The pull request body carries the release note: old and new labels, no overlap period, how to keep an old
  total. Check: the body.
- [x] 1.7 Check: `task verify` passes on a clean tree, at `59fc41f7`, and again at
  `ae255252` after merging `main` at `c21b4f05`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record,
  <https://github.com/C360Studio/semengine/pull/1131#issuecomment-8070168155>, at `f759e555`.
- [x] 2.2 Archive: `openspec archive rule-metrics-pack-id` in one documents-only commit. Check: `task spec:check`.
