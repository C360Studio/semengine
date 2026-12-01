# Tasks: rule-core-10-entity-input

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A,
B, C (task groups 2, 3, 4) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [x] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`, or under
  hold-my-beer a judge writes `Judged-by:`. Check: `task spec:queue` shows no hold.
- [x] 1.2 A cross-provider judge answers, before any code: "Is this the right shape for the entity input's connection
  ownership, readiness, boot and bootstrap: a `graph/follower` plug-in on the component manager's connection with one
  keys-only watch and `Entry.Replay` (D1); the watch set from the enabled rules' patterns inside ADR-094's boot-fixed
  envelope, the entity keys refused without an entity input (D2); no entity message (D3); a put evaluating only its
  delivered revision, with put/delete/recreate ordering and a fixed read snapshot (D4, D7-D9 ruling); `Start` failing
  transient after the startup wait (D5); every entry completed exactly once, after its work, `Failed` reporting 0,
  intake stop ending the follower and drain stopping it before the keyed pool (D8); one bootstrap admission per
  replayed key, a transient failure with no action retried alone at most three times, one and two seconds apart, not
  once input stopped, a sibling that acted consumed and a permanent failure never retried (D7); delete cleanup only
  where records may exist (D9); damaged entities per key in place of the kill switch, kept through failed reads by
  `Follower.CompleteUnread` (D10); one status key per pack, no rule gauges (D11); one copy per pack (D12); and no
  own-write skip, fence, generation or `UpdateWatchBuckets` (D6, D13)?" (`design.md` D1-D13), recording `Judged-by:`
  on PR #824 (owner ruling, #9 comment 7256403168), or the owner declines. Check: the comment URL.
  Done: Yes at 5bf3f597 (round 3 of 3), codex (gpt-6.2-astra, high), PR #824 comment 7296922940.
- [x] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved (for example #761). Check:
  `git log -1 origin/main`.
  Done: `origin/main` at 49b5472e, the branch's merge base; nothing to merge.

## 2. Unit A: input and readiness

- [x] 2.1 Re-measure inventory § 1's ranges on the pin into `notes/2.1.md`, and record main's nats.go version.
  Premise: `inventory.md` § 1 (estimates). Check: the note lists carried, moved and dropped ranges.
  Done: `notes/2.1.md`; file sizes match, `processor.go`'s ranges sum to 304 (not ~350) and `rule_integration_test.go`'s
  to 500 (not 496); nats.go v1.55.0.
- [x] 2.2 `TestEntryMarksReplay` (the marker observed consumed before the live write) and
  `TestCompleteUnreadKeepsDamage` first, seen to fail, then `Entry.Replay` and `Follower.CompleteUnread`. Premise:
  `graph/follower/follower.go:54-66`, `:258-279`, `:379-383`. Check: both pass; matches the `entity-state-follower`
  delta.
  Done: `graph/follower/follower.go`; both failed against a stub and pass, mutation checks in `notes/2.2.md`.
- [x] 2.3 `readiness.KeyRule` becomes `readiness.RuleKey(packID)`. Premise: `graph/readiness/watcher.go:65-67` (no
  reader, `git grep KeyRule`). Check: `task verify`; ledger line in 5.1.
  Done: `graph/readiness/watcher.go`, `TestRuleKeyIsOnePerPack`; no `KeyRule` left outside `openspec/changes`.
- [x] 2.4 Tests first, each seen to fail: `TestEntityInputAdmission` (D2 refusals, the three keys without an entity
  input), `TestDeclarePortsMatchesConstruction`, `TestConfigRefusesUnknownKeys` (`entity_watch_buckets`),
  `TestStartFailsWithoutEntityStates`, `TestReadinessPerPack` (empty bucket: each key reaches `bootstrap_complete`),
  the lifecycle suite with an entity input (the follower stopped by `Stop`). Premises: `config.go:167-171`,
  `processor.go:175-196`, `:296-388`, `follower.go:155-219`, `processor_integration_test.go:100-145`,
  `metric/registry.go:29-46`. Check: each failed against the base (`notes/2.4.md`), then passes.
  Done: `processor_test.go`, `entity_input_integration_test.go`, `processor_integration_test.go`; each failed against
  `72559986` and passes; mutation checks in `notes/2.4.md` (the follower join detected in 8 of 10 runs).
- [x] 2.5 Admission, the three keys, follower open and run under a child of the run context, its stop first in drain,
  Health with `Stuck()`, the per-pack key; Deliver completes every entry (no evaluation yet); `debounce_delay_ms`
  is admitted here and unread until 4.2. Check: 2.4 passes;
  `task verify` on a clean tree.
  Done: `processor/rule/config.go`, `processor.go`, `delivery.go`, `input.go`, `entity_input.go`; choices in
  `notes/2.5.md`; `task verify` passed on a clean tree at the commit that ticks this task (reported on PR #824 at the
  unit's review).

## 3. Unit B: the entity path

- [x] 3.1 Tests first, each seen to fail: `TestEntityRuleFiresOnEntityWrite`, `TestUnmatchedEntryCompletes`,
  `TestEnvelopeCompletesAfterEvaluation`, `TestEntityReadsCurrentState`, `TestBootstrapAdmitsOnePerKey`,
  `TestBootstrapRetryPublishesOnce` (A and B at revision 7), `TestPermanentLookupNotRetried`, `TestNoRetryAfterStop`,
  `TestEntityDeleteExitsAndClearsRecords`, `TestDeleteClearsMessageRuleRecords`, `TestReplayedTombstoneListsNothing`,
  `TestDuplicateDeliveryFiresOnce`,
  `TestDamagedEntitySkippedAndCleared`, `TestOwnWriteStopsAtCap`, `TestEntityMetrics`, `TestHaltStopsEntityInput`,
  `TestStopFinishesHeldEntityEvaluation`, `TestPutDeleteRecreateOrder` (held lane, ordered put/delete/recreate, a
  detached debounce batch), `TestFailedReadKeepsDamage` (an exhausted Get, then a newer corrupt revision held while an
  earlier live put reads it and finishes as superseded; Health names the key until a higher valid decoded delivery
  or a higher delivered tombstone). `TestEntityReadsCurrentState` records the observed errors of Get after delete and
  after purge at the merge pin (design Risks, boot and probe wording). Premises:
  `evaluation.go:76-85`, `:185-208`, `fire.go:88`, `:117-129`,
  `message_path.go:121-185`, `delivery.go:146-205`, `:254-294`, `state_tracker.go:224-242`,
  `graph/follower/damaged.go:18-41`, `processor/graph-index/index.go:160-235`, pin `message_handler.go:246-362`.
  Check: each failed against a stub (`notes/3.1.md`), then passes.
  Done: `entity_path_integration_test.go`, `entity_rig_integration_test.go`, `TestEvaluatorDelete`; each failed against
  the stub and passes; mutation checks and the observed `Get` errors in `notes/3.1.md`, with what debounce adds. The
  detached debounce batch of `TestPutDeleteRecreateOrder` is proven under 4.2.
- [x] 3.2 Deliver's pattern filter and completion rule, lane submit and job context, re-read, bootstrap admission,
  retry, delete cleanup, damage, intake stop, metrics (D6-D9, D13, D14). Check: 3.1 passes; `task verify` on a clean
  tree.
  Done: `processor/rule/entity_input.go`, `evaluation.go`, `delivery.go`, `metrics.go`; choices in `notes/3.2.md`;
  `task verify` passed on a clean tree at the commit that ticks this task (reported on PR #824 at the unit's review).

## 4. Unit C: debounce, docs, forwarded tests

- [x] 4.1 Move graph-index's `revisionCoalescer` to `internal/revcoalesce` with its tests, unchanged in behaviour.
  Premise: `processor/graph-index/revision_coalescer.go:9-70`. Check: graph-index's tests pass; `task verify`.
  Done: `internal/revcoalesce`, the take half of a window's end unexported; graph-index's
  `TestUnreadableKeyRemovalOutlastsCoalescedWrite` runs the coalescer's own window; choices in `notes/4.1.md` and
  `notes/review-1.md`.
- [x] 4.2 `TestDebounceFoldsUpdates` first, then debounce on it (D4). Check: passes; `task verify`.
  Done: `processor/rule/entity_input.go`, `debounce_integration_test.go`; `TestPutDeleteRecreateOrder` gained the
  detached debounce batch; the lifecycle suite with an entity input folds; seen to fail and choices in
  `notes/4.2.md`.
- [x] 4.3 Forwarded tests as NATS processor tests: semteams' four action test shapes and two evaluator tests, pin
  `rule_integration_test.go:71-221` and `:772-964` (inventory § 15 items 10 and 13), rewritten to the harness rules
  (§ 10). Check: listed in `notes/4.3.md` with what each proves; `task verify`.
  Done: `processor/rule/forwarded_integration_test.go`, seven tests listed with what each proves, the hand mutants that
  show each can fail, in `notes/4.3.md`.
- [x] 4.4 Docs: `processor/rule/docs/entity-watching.md` (F7 fixed, D12 stated), the rule half of `entity-or-bucket`,
  the README's "not yet available", `docs/boot.md:61-71`'s reader list, D11's operational cost (no rule readiness
  gauges, no status-publish-failure counter). For the boot guidance, exercise the documented warm restart with an
  entity pack enabled alongside the existing readers and record the pack count, versions and observed result under
  the documented max_pending setting (`notes/4.4.md`). Check: `task docs:check`; the note exists.
  Done: `processor/rule/docs/entity-watching.md`, the README, `doc.go`, `configuration.md`, `operations.md`,
  `conditions.md`, `state-tracking.md`, the skill and `docs/boot.md`; every stale "no entity input" statement found by
  a grep of the rule docs corrected; the warm restart with one entity pack passed with no slow consumer, in
  `notes/4.4.md`, with the exact probe in `notes/4.4-probe.md` and the raw output in `notes/4.4-run.md`.

## 5. Ledger, forwards, close-out

- [x] 5.1 Ledger: the `processor/rule` row (entity input; D3's `adapt` reason; D6, D11, D13 dropped surface), the
  `graph/follower` row (`Entry.Replay`), the `graph/readiness` row (`RuleKey`), the moved coalescer. Check:
  `task ledger:diff -- processor/rule graph/readiness processor/graph-index`; the `Entry.Replay` line is read in the row
  whose `destination` is `graph/follower`.
  Done: `docs/admission-ledger.yaml`: the `processor/rule` row (entity input, D3's `adapt` reason, D6, D11 and D13's
  dropped surface, tests), the `graph/follower` row (`Entry.Replay`, `CompleteUnread`), the `graph/readiness` row
  (`RuleKey`), the `processor/graph-index` row and a new `processor/graph-index/revision_coalescer.go` row for
  `internal/revcoalesce`; the check exits 0 for all three rows.
- [x] 5.2 Comments: #789 (what landed); #477 (rule does not fit graphview); #68 (the gauge site not carried); #790,
  #791 (ruling item 4 for the owner lane passes on; no `UpdateWatchBuckets`; PR 12 refuses hot-adding an entity rule
  to a pack without an entity input); semteams' config change in the PR body. Check: comment URLs in the PR body.
  Done: #789 c7299992269, #477 c7299992755, #68 c7299993193, #790 c7299993607, #791 c7299994022; notes linked
  in PR #824 c7299996697; URLs and the semteams change in the PR body.
- [x] 5.3 `implemented-by:` and `reviewed-by:` in the PR body; `task merge:check -- 824`. Check: it passes.
  Done: both lines in the PR body; Codex APPROVE at 0f9706db (c7301316012); `task merge:check -- 824` ok there.
