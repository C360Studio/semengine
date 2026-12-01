# Design: rule-core-10-entity-input

Split plan PR 10 (#789). Pin paths are SemStreams `8b99efe9`, `processor/rule/`; main paths are at base `6019fb91`.
Evidence: `inventory.md` (INVENTORY PASS, round 2); § n and F n are its sections and findings.

## Context

- Main reads messages only. A kv-watch input is refused (`config.go:167-171`), and so is an enabled entity rule
  (`processor.go:175-196`).
- PR 9's run state, lanes, halt and drain are at `delivery.go:47-89`, `:146-166` and `:254-294`. PR 7's `evaluate`
  takes the entity, revision and bootstrap flag (`evaluation.go:23-33`, `:76-85`, `:185-208`).
- The pin's watcher copies the startup wait, latch, heartbeat, publisher and gauges (F2) and does not compile on
  main (§ 3). It turns evaluation off process-wide on one damaged value (F3).
- `graph/follower` is main's `ENTITY_STATES` watch with readiness, used by four components (ledger `:4706-4708`).
  graph-index is the model plug-in. Deliver blocks on `SubmitBlocking`, lanes call `Complete`, and a key the
  validator refuses is settled in Deliver (`processor/graph-index/index.go:160-235`).
- The forwards on #789 bind this change (§ 15).

## Goals / Non-Goals

Goals: entity rules fire on `ENTITY_STATES` changes, with recovery, deletes, damage and readiness, on PR 9's run
state, inside ADR-094's boot-fixed envelope.

Non-goals: cron (#790), hot reload (#791), the owner lane (D13), replicas of one pack (D12), readiness readers
(#635).

## Decisions

**D1. Who holds the watch, the envelope and damaged entities.**

- (a, recommended) A `graph/follower` plug-in.
  - One keys-only `WatchAll` (`follower.go:251`).
  - Startup wait, envelope, heartbeat, lost feed and `Stuck` come from the follower.
  - The follower gains `Entry.Replay bool`: true for an entry delivered before the end-of-replay marker
    (`follower.go:266-275`). A plug-in cannot tell replay from live today (`:54-66`). It is new exported surface
    with one production reader (D7) and a spec delta.
  - Blast radius: `processor/rule`; the other plug-ins ignore the field. About 600 pin lines are not carried.
- (b) A `pkg/graphview` view. It does not fit: it coalesces to a display tick for subscribers
  (`pkg/graphview/doc.go:1-15`), with no per-revision completion, `GRAPH_STATUS` publisher or bootstrap target.
  Rule's work is per revision. This answers #477 for rule.
- (c) Rewrite the pin's watcher: a new duplicate owner (F2, outside Bounded port scope).
- (d) A key filter in the follower: changes ADR-108 D4's single `WatchAll`.
- (e) No follower change: rule reads the stream's last sequence once at `Start` (as `follower.go:546-557` does),
  and an entry at or below it is a replay entry.
  - Cost: one status read, and a second spelling of the replay boundary beside the follower's marker and
    bootstrap target. Replay is determined solely by observed marker position under (a); how either option
    classifies a write made during the replay is not promised.
  - It forecloses nothing; (a) keeps one home for snapshot-then-live (ADR-108 D4).
- Proof: `TestEntryMarksReplay` (follower, NATS), `TestEntityRuleFiresOnEntityWrite`.

**D2. One spelling of the watch set, and the entity input.**

- (a, recommended) The enabled rules' `entity.pattern` values are the filter. The entity input is exactly one
  kv-watch input of `ENTITY_STATES` with no key filter and no history (as `graph-index/config.go:44-56`).
  - Refused at construction, naming port, rule or key:
    - `entity_watch_buckets` (unknown since PR 8);
    - an enabled entity rule with no entity input;
    - another kv-watch shape, or a second kv-watch input;
    - an entity input when no rule has a pattern;
    - `debounce_delay_ms`, `startup_attempts` or `startup_interval_ms` without an entity input (surface audit (b)).
  - A pack whose entity rules are all disabled keeps its watch, because ADR-094 fixes the envelope at boot
    (`094-…md:88-92`). PR 12's hot activation then changes only the filter.
  - PR 12 must refuse hot-adding an entity rule to a pack booted without an entity input (forward to #791).
- (b) Keep `entity_watch_buckets` and refuse unreachable rules. Patterns are written twice, which semteams
  cross-checks by test (§ 9), and PR 12 would have to change the watch, which ADR-094 forbids.
- (c) The port's `Keys`: a third spelling, with the same conflict.
- Proof: `TestEntityInputAdmission`, `TestDeclarePortsMatchesConstruction`, `TestConfigRefusesUnknownKeys`.

**D3. The entity message (a change to the approved plan, for the judge).**

- `split.md:20` and `:80-82` move `entityStateToMinimalMessage` to a registered payload. Its only reader,
  `ExecuteEvents` (pin `message_handler.go:206`), went with owner decision 1 (F4).
- (a, recommended) Do not build it; the ledger `adapt` item says "no reader after decision 1".
- (b) Register an `entity.state.v1` payload no one reads (surface audit (a)).

**D4. Keys only, re-read, debounce.**

- (a, recommended) A keys-only watch (`follower.go:97-101`), which reduces the bytes held under #750 and
  `docs/boot.md:61-71`.
  - The job reads the entity through `kvcatalog.OpenCatalogReader` and `Get` and decodes it with
    `graph.UnmarshalEntityState(key, …)`, which is current truth (ADR-108 D4).
  - A put evaluates only when its read revision equals its delivered revision; a newer read supersedes it, and a
    put whose read finds the key gone evaluates nothing. The ordering rule below (D4, D7, D8, D9) governs.
  - Debounce: graph-index's `revisionCoalescer` (`processor/graph-index/revision_coalescer.go:9-70`), which keeps
    each key's greatest delivered revision, moves to `internal/revcoalesce`, and graph-index and rule both use it.
  - With `debounce_delay_ms` above 0, live puts are folded; the job's delivered revision is the greatest folded
    one. A delete removes its key from the coalescer, then goes to the lane. Replay entries bypass it.
  - At stop, folded keys are left incomplete, and the next start's replay evaluates them.
- (b) `CoalescingSet` plus a side map of revisions: a third copy of the same idea. graph-embedding is the sweep's
  next adopter.
- (c) Watch with values: brings #750 back for semteams' near-whole-bucket watch.
- (d) Drop debounce: 0 consumer uses, but it is admitted surface.
- Proof: `TestEntityReadsCurrentState`, `TestDebounceFoldsUpdates`, `TestPutDeleteRecreateOrder`, and graph-index's
  coalescer tests, which move.

**D5. Start without `ENTITY_STATES`.**

- (a, recommended) `follower.Open` waits within `startup_attempts` × `startup_interval_ms` (the same keys and
  defaults as the other followers). `Start` then fails classified transient, and the cleanup releases what was
  built.
- (b) The pin's Warn and degraded latch (F9): the component runs inputless.
- Proof: `TestStartFailsWithoutEntityStates`.

**D6. Own-write skip.**

- (a, recommended) Not carried. Main's writer drops the revision it wrote (`triple_writer.go:130-133`).
  - A rule sees its own write as a later revision. A while_true rule stops at the firing cap (`fire.go:119-120`,
    default 3).
  - A rule that sets `max_iterations: 0` (`action_id.go:12-15`) loops on its own writes, as any rule loop does
    (#704).
  - This changes pin behaviour; it is named for the judge.
- (b) Port it: the writer returns revisions, plus a TTL map and a sweeper (F13).
- Proof: `TestOwnWriteStopsAtCap`.

**D7. Bootstrap admission and the transient retry (PR 7's forward, a SHALL).**

- Bootstrap means the first `Replay` entry of a key that matches an entity rule.
  - Later entries of that key are live; a key twice in the replay is not promised either way (§ 6 (b)).
  - The admitted-key set holds one entry per replayed key that matches an entity rule, and is dropped at the
    first entry with `Replay` false.
- Retry: within the key's job, a rule whose evaluation failed transiently with no action attempted
  (`attempted()` false, `fire.go:88`) is evaluated again alone, on the same snapshot and flag.
  - A transient failure of the job's `Get` is retried before any rule acts; the first successful read supplies the
    snapshot, fixed for the per-rule retries (the ordering rule below).
  - Bound: at most three attempts, one then two seconds apart; then logged at Error and counted `exhausted`.
- No retry once input has stopped (intake stop or drain): the failure is counted `exhausted`. Nothing ran and
  nothing was saved, so the next start's replay evaluates the key again.
- A rule that attempted an action is consumed for the snapshot, even if its save failed.
- A failure not classified transient is not retried: a lifecycle read that fails permanently (a decode error), an
  invalid rule, a conflict.
- Live updates follow the same rule, since nothing redelivers them.
- (b) No retry: a restart's recovery is lost on one transient lookup.
- (c) Retry the whole snapshot: siblings run twice.
- Proof:
  - `TestBootstrapRetryPublishesOnce`: A and B saved matching at revision 7, B's first lookup transient; each
    publishes once.
  - `TestBootstrapAdmitsOnePerKey`.
  - `TestPermanentLookupNotRetried`.
  - `TestNoRetryAfterStop`.

**D8. Joining PR 9's run state, and completion.**

- Lanes are shared (recommended). Entity jobs go into PR 9's keyed pool on the entity ID (`delivery.go:168-205`).
  Entity and message rules never share a record (`processor.go:54-56`), but one entity stays in order across both.
  A separate pool would need a second drain and halt, which PR 9's forward rules out.
- Contexts: Deliver submits under the follower's context (`follower.go:247-283`), so ending it frees a blocked
  submit. The job evaluates under the lane's context, the run context (as graph-index, `component.go:270-276`).
- Every delivered entry ends exactly one way, and nothing else holds the floor:
  - Completed in Deliver: a put whose key no enabled entity rule matches, and such a delete when the pack has no
    message input; with a message input, that delete goes to its lane for D9's cleanup. A key the KV validator
    refuses is completed there too; a put of one is first reported damaged (graph-index `settleUnreadable`,
    `index.go:185-197`).
  - Completed by its job, after its rules, actions, saves and notifications, on any outcome. That covers success,
    a put read as absent or superseded, damage (D10), every counted failure (D14), and a panic outside a rule,
    counted `panic`. Ordering and outstanding replay work follow the ruling below; whether a job calls `Complete`
    or `CompleteUnread` follows D10's round-2 ruling.
  - Left incomplete only when input has stopped, a submit is refused because the follower's context ended, or
    the key is still folded at stop. The next start's replay redoes these.
- `Failed` returns 0 and no reasons. Nothing redelivers an entity update, so a failure is final and is counted,
  not held as unresolved. `bootstrap_complete` therefore means "replayed and dealt with" (ADR-084 D2).
- Intake stop: `haltIntake` (`delivery.go:146`) also ends the follower's context. Queued jobs start nothing, Health
  says why, and the envelope goes stale.
- Drain: end the follower's context and wait for `Run`, which stops the watch through `kvwatch.Stop` and joins its
  heartbeat (`follower.go:232-299`). Then stop the coalescer, then PR 9's order through `pool.Shutdown` and
  `cancel` (`delivery.go:254-294`).
- `announceFirings` takes an entity in place of a message.
- Proof: `TestUnmatchedEntryCompletes` (the envelope reaches `bootstrap_complete`),
  `TestEnvelopeCompletesAfterEvaluation`, `TestStopFinishesHeldEntityEvaluation`, `TestHaltStopsEntityInput`, and
  the lifecycle suite with an entity input.

**D9. Deletes.**

- (a, recommended) A delete or purge entry is applied as delivered and never decoded (ADR-074 `:99-103`). Matching
  entity rules are evaluated as not matching, so a saved match fires `on_exit`.
- Then `DeleteAllForEntity` (`state_tracker.go:224-242`) runs if any matching rule had a record, or if the pack
  has a message input, since message rules' records keyed by that entity may exist.
- A restart replays one tombstone per deleted key. Without the condition, each would cost a filtered listing of
  `RULE_STATE` (`:234`), which is unmeasured; with it, a pack with no message input lists nothing for a tombstone
  whose rules hold no record.
- #821 does not bite: the entity's lane serialises this pack's writers in one process (D12). It stays open.
- (b) List on every delete: boot cost grows with the number of tombstones.
- (c) Remove only entity rules' records: stale message-rule state outlives the entity.
- Proof: `TestEntityDeleteExitsAndClearsRecords`, `TestDeleteClearsMessageRuleRecords`,
  `TestReplayedTombstoneListsNothing`.

**D4, D7, D8, D9 — Put and delete ordering (judge ruling, task 1.2 round 1).** A busy lane can otherwise let put 10
read and save recreated revision 12, then delete 11's `DeleteAllForEntity` erase it, and put 12 fire its entry again
(`evaluation.go:82` does not guard `state_tracker.go:234`).

A put may evaluate a value only when its read revision equals the delivered revision selected for that job (the
greatest folded delivery for debounce). If the read is newer, the put is superseded. Its job must not apply the newer
value ahead of an intervening tombstone. A pending bootstrap recovery follows the key to the first evaluable value of
the same incarnation, or ends at its tombstone. Keep that replay work outstanding until either outcome or a declared
terminal failure. Apply a delete before evaluating a recreated entity. A superseded debounce batch must not submit
stale work after the same key’s delete. Each delivered revision reaches a terminal outcome once. A key-scoped
completion may cover several folded revisions after the work they represent is terminal.

Retry a transient Get before any rule acts. The first successful read supplies the snapshot. Once acquired, keep that
snapshot fixed for per-rule evaluation retries. Apply D7’s attempt limits and intake-stop rule.

Prove with a held lane and ordered put/delete/recreate deliveries, including a detached debounce batch: the old saved
match exits once, the recreated match enters once, the recreated record survives, and bootstrap completion waits for
the admitted recovery to settle. Test: `TestPutDeleteRecreateOrder`.

**D10. Damage and Health.**

- A value `UnmarshalEntityState` refuses is reported with `ReportDamaged` and its rules are not evaluated. How the
  revision completes, and what clears the damage, is the round-2 ruling below.
- Health is `lifecycle.Health` given the intake-stop reason joined with `follower.Stuck()`: a lost feed, damaged
  entities, or a failed status read (`component/lifecycle_type.go:102`).
- This changes pin ADR-079 (`:38-46`, `:68-72`, the rule kill switch) on the basis of the ADR-109 amendment
  (`:5-11`) and ADR-074's port header (`:14-22`). It is named for the judge.
- Proof: `TestDamagedEntitySkippedAndCleared`.

**D8, D10 — Damage through failed reads (judge ruling, task 1.2 round 1).** `Follower.Complete` clears earlier damage
before advancing the watermark (`follower.go:379-383`), so three failed Gets for put 11 after damage at revision 10
would make the key look repaired without decoding a value.

Completing a terminal read failure advances the delivery watermark while preserving known damage. Clear damage only on
evidence of a higher valid decoded value or a higher delivered tombstone. Test damage, an exhausted Get on a later
delivery, then a valid write or deletion. Health must name the damaged key through the failed read.

**D10 — Completion and damage (judge ruling, task 1.2 round 2).** With damage recorded at 10, a live job for put 11
that reads a corrupt revision 12 and skips it as superseded must not clear the damage before 12's own job runs; nor
may a read that finds the key absent before its tombstone is delivered.

The follower gains `CompleteUnread(key, revision)`, which records watermark progress and counts the completion while
preserving known damage. When a delivery reaches its terminal outcome, the rule processor uses `Complete` for a put
it successfully decoded at the selected delivered revision or for a delivered tombstone. It uses `CompleteUnread` for
every other terminal put, including an absent or superseded read, an exhausted Get, and a decode refusal after
reporting damage. Outstanding bootstrap work stays outstanding under D4/D7/D8/D9.

In `TestFailedReadKeepsDamage`, also hold delivery of a newer corrupt revision while an earlier live put reads it and
finishes as superseded. After the earlier put completes, Health still names the damaged key. A higher valid decoded
delivery or a higher delivered tombstone clears it.

Spec deltas: `entity-state-follower` ("A completion can keep recorded damage") and `rule-processor` ("A failed read
keeps known damage").

**D11. Readiness key and gauges.**

- (a, recommended) Key `rule.<pack_id>`, a valid KV key (`natsclient/kv_key_contract.go:94-108`), one per
  producer (ADR-088 D1).
  - `readiness.KeyRule` (`graph/readiness/watcher.go:65-67`), which has no reader, becomes
    `readiness.RuleKey(packID)`.
  - No metrics registry is given to the follower, so no readiness gauges. A gauge name cannot hold a pack ID (it may
    contain `=`), and the registry refuses one gauge with different labels (`metric/registry.go:29-46`).
  - This changes ADR-066's gauge half for rule (accepted by the judge). Operational cost, documented in
    `entity-watching.md`: no readiness gauges for rule, and with a nil registry the follower's status-publish-failure
    counter (`graph/readiness/gauges.go`) is not registered either; the envelope on `GRAPH_STATUS` and Health are the
    only readiness signals.
- (b) Per-pack gauges with a label: changes `graph/readiness` for every producer.
- (c) One key and a service refusal of a second entity pack: new service surface.
- Proof: `TestReadinessPerPack`.

**D12. Replicas.**

- (a, recommended) Declared: run one copy of a pack with entity rules. Every copy watches every entity and runs each
  action; a KV watch shares nothing.
- (b) A lease: new durable surface no consumer has asked for.

**D13. Fence, owner lane, generation, `UpdateWatchBuckets` (ruling item 4).**

- (a, recommended) Not carried.
  - The fence covered overlapping watchers and revision-0 deletes (pin `entity_evaluation_fence.go:211-227`). Now
    there is one watch, each (rule, key) is evaluated once at a time (`evaluation.go:181-183`), lower and equal
    revisions are skipped (`:82-85`), and a deleted entity has no record to exit twice.
  - ADR-094 fixes the watch set at boot (F6), so generation and `UpdateWatchBuckets` have no allowed caller.
    ADR-088 D5 becomes one generation per process (`109-…md:223`).
  - Item 4 for the owner lane passes to PR 11 or PR 12.
- (b) Carry the fence: 366 lines.
- Proof: `TestDuplicateDeliveryFiresOnce`.

**D14. Metrics.**

- (a, recommended) `semengine_rule_entity_updates_total{pack_id}` and
  `semengine_rule_entity_failures_total{pack_id,reason}`.
  - Reasons are set at each site: `exhausted`, `invalid`, `conflict`, `save`, `panic`, `damaged`,
    `notification`. An entity update's failed notification is counted here, not in the message counter.
  - The pin's duration, trigger, transition and debounce collectors are not carried; the debounce one was
    mislabelled (F12).
- (b) One failures counter with an `input` label: renames PR 9's spec'd `message_failures_total`.
- (c) Count entity failures in the message counter: a misleading name.
- Proof: `TestEntityMetrics`.

**D15. Split.** Three units, about 1,050 production and 3,000 test lines:

- A: input and readiness (D1, D2, D5, D10 Health, D11);
- B: the entity path (D6-D9, D13, D14);
- C: debounce, docs and forwarded tests (D4, § 15 items 10 and 13).

## Risks / Trade-offs

- A retry holds its lane up to about three seconds. With 8 lanes of depth 64 (`delivery.go:23-26`), messages
  queued behind it wait during an outage.
  - JetStream deliveries keep heartbeating (`input.go:41-54`).
  - A core NATS message backs up into nats.go's pending buffer; how far is not promised.
  - Stop does not wait out retries (D7).
- An action held more than 30 s turns the envelope degraded (`follower.go:104-109`).
- A blocked Deliver does not push back on the server. Entries collect in nats.go's subscription buffer, which has
  message and byte limits; keys-only shrinks bytes, not count. How far nats.go buffers a blocked keys-only watch,
  and what it drops, is not promised (#750, #765 measured drops on this follower).
  - Trigger: a large replay feeding rules with slow actions. nats.go then recreates the ordered consumer and
    resumes after the last delivered entry, measured at v1.55.0 (#750), not promised. Nothing declares the drop. If
    an entry were lost, its revision would never be observed, so the floor would not wait for it.
- A superseded put evaluates nothing and a later delivery does the work: current-truth semantics.
- Library statements:
  - Keys-only entries keep delete markers and the end-of-replay marker: the existing
    `TestKeysOnlyEntriesCarryNoValue` probes replayed and live tombstones and the marker.
  - A key appearing once in the replay, and key order: not promised.
- Boot and probe wording (judge ruling, task 1.2 round 1): Replay is determined solely by observed marker position.
  Classification of a concurrent write by wall-clock time is not promised. The exact result of Get after delete or
  purge is unverified here. Record the observed errors for both in TestEntityReadsCurrentState at the merge pin.
  Blocked keys-only watch buffering, loss and recovery are not promised. For the boot guidance, exercise the
  documented warm restart with an entity pack enabled alongside the existing readers and record the pack count,
  versions and observed result under the documented max_pending setting.
- Residual: no probe of a blocked watch, or of the cost of replayed tombstones when a message input forces the
  listing.

## Migration Plan

- semteams: delete `entity_watch_buckets` from `configs/flow-bootstrap.json:274-278` and
  `e2e-flow-bootstrap.json:239-243`; keep its kv-watch input; rewrite `test/contract/flow_bootstrap_test.go:149-173`
  and `predicate_contract_test.go:600-625`. If it does nothing, boot fails naming the key.
- semboids: nothing. No stored-state migration.
- Merge order: after #761 if it lands first; probes run at main's nats.go at merge.

## Open Questions

- For the judge: D3 changes the approved plan. D6, D10 and D11 change pin or ADR behaviour (ADR-079, ADR-066).
  D1, D10 and D11 add or change exported surface (`Entry.Replay`, `Follower.CompleteUnread`, `readiness.RuleKey`).
  D4 moves graph-index's coalescer. Recommended answers as marked.
