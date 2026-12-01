# Tasks: rule-core-10-entity-input

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Units A,
B, C (task groups 2, 3, 4) each end at a local clean-tree `task verify` pass and are a stop for review.

## 1. Design

- [ ] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`, or under
  hold-my-beer a judge writes `Judged-by:`. Check: `task spec:queue` shows no hold.
  Hold: OPEN-Q proposal awaits owner approval
- [ ] 1.2 A cross-provider judge answers, before any code: "Is this the right shape for the entity input's connection
  ownership, readiness, boot and bootstrap: the rule processor as a `graph/follower` plug-in on the component
  manager's connection, with one keys-only watch and an entry field marking replay deliveries (D1); the watch set
  taken from the enabled rules' patterns, inside ADR-094's boot-fixed envelope (D2); no entity message (D3); `Start`
  failing transient after the startup wait (D5); the lane completing a revision only after its work, halt ending the
  follower and drain stopping it before the keyed pool (D8); one bootstrap admission per key and run, and a transient
  failure with no action retried alone at most three times, one and two seconds apart, a sibling that acted consumed
  and a permanent failure never retried (D7); damaged entities reported per key in place of the kill switch (D10);
  one status key per pack and no rule readiness gauges (D11); and no own-write skip, fence, generation or
  `UpdateWatchBuckets` (D6, D13)?" (`design.md` D1-D13), recording `Judged-by:` on PR #824 (owner ruling, #9 comment
  7256403168), or the owner declines. Check: the comment URL.
- [ ] 1.3 Start once 1.1 and 1.2 are done; merge `origin/main` first if it moved (for example #761). Check:
  `git log -1 origin/main`.

## 2. Unit A: input, readiness, lifecycle

- [ ] 2.1 Re-measure inventory § 1's ranges on the pin into `notes/2.1.md`, and record main's nats.go version.
  Premise: `inventory.md` § 1 (estimates). Check: the note lists carried, moved and dropped ranges.
- [ ] 2.2 Follower replay field: test first, `TestEntryMarksReplay` (entries before the marker flagged, after it not,
  keys-only included), seen to fail, then the field. Premise: `graph/follower/follower.go:54-66`, `:258-279`. Check:
  the test passes; `entity-state-follower` delta matches.
- [ ] 2.3 Tests first, each seen to fail: `TestEntityInputAdmission` (D2 refusals and admissions, naming port or
  rule), `TestDeclarePortsMatchesConstruction` (updated), `TestConfigRefusesUnknownKeys` (`entity_watch_buckets`
  named), `TestStartFailsWithoutEntityStates`, `TestReadinessPerPack`, `TestEnvelopeCompletesAfterEvaluation`,
  `TestHaltStopsEntityInput`, `TestStopFinishesHeldEntityEvaluation`, the lifecycle suite with an entity input.
  Premises: `config.go:167-171`, `processor.go:175-196`, `:296-360`, `delivery.go:146-166`, `:254-294`,
  `processor_integration_test.go:100-145`, `follower.go:155-219`, `metric/registry.go:29-46`. Check: each failed
  against the base (`notes/2.3.md`), then passes.
- [ ] 2.4 Admission, the three keys, follower open and run, intake stop and drain, Health stuck states, per-pack key
  (D1, D2, D5, D8, D10, D11). Check: 2.3 passes; `task verify` on a clean tree.

## 3. Unit B: evaluation

- [ ] 3.1 Tests first, each seen to fail: `TestEntityRuleFiresOnEntityWrite`, `TestEntityReadsCurrentState`,
  `TestBootstrapAdmitsOnePerKey`, `TestBootstrapRetryPublishesOnce` (A and B at revision 7),
  `TestPermanentLookupNotRetried`, `TestEntityDeleteExitsAndClearsRecords`, `TestDuplicateDeliveryFiresOnce`,
  `TestDamagedEntitySkippedAndCleared`, `TestOwnWriteStopsAtCap`, `TestEntityMetrics`. Premises:
  `evaluation.go:76-85`, `:185-208`, `fire.go:88`, `:117-129`, `message_path.go:121-185`, `state_tracker.go:224-242`,
  `graph/follower/damaged.go:18-38`, pin `message_handler.go:246-362`. Check: each failed against a stub
  (`notes/3.1.md`), then passes.
- [ ] 3.2 Deliver, the pattern filter, lane, re-read, bootstrap admission, retry, delete, damage, metrics (D4 re-read,
  D6, D7, D9, D13, D14). Check: 3.1 passes; `task verify` on a clean tree.

## 4. Unit C: debounce, docs, forwarded tests

- [ ] 4.1 `TestDebounceFoldsUpdates` first, then debounce (D4). Premise: `internal/cache/coalescing_set.go:74`,
  `:179`, `:195`. Check: passes; `task verify`.
- [ ] 4.2 Forwarded tests as NATS processor tests: semteams' four action test shapes and two evaluator tests, pin
  `rule_integration_test.go:71-221` and `:772-964` (inventory § 15 items 10 and 13), rewritten to the harness rules
  (§ 10). Check: listed in `notes/4.2.md` with what each proves; `task verify`.
- [ ] 4.3 Docs: `processor/rule/docs/entity-watching.md` (F7 fixed, D12 stated), the rule half of `entity-or-bucket`,
  the README's "not yet available", `docs/boot.md:61-71`'s reader list. Check: `task docs:check`.

## 5. Ledger, forwards, close-out

- [ ] 5.1 Ledger: the `processor/rule` row (entity input, D3's `adapt` reason, D6, D11, D13 dropped surface), the
  `graph/follower` row (replay field). Check: `task ledger:diff -- processor/rule`.
- [ ] 5.2 Comments: #789 (what landed); #477 (rule does not fit graphview, D1); #68 (the gauge site not carried);
  #790, #791 (ruling item 4 for the owner lane passes on; no `UpdateWatchBuckets`); semteams' config change named in
  the PR body. Check: comment URLs in the PR body.
- [ ] 5.3 `implemented-by:` and `reviewed-by:` in the PR body; `task merge:check -- 824`. Check: it passes.
