# Design: rule-core-10-entity-input

Split plan PR 10 (#789). Pin paths are SemStreams `8b99efe9`, `processor/rule/`; main paths are at base `6019fb91`.
Evidence: `inventory.md` (INVENTORY PASS, round 2). Section numbers below (§ n, F n) are the inventory's.

## Context

- Main reads messages only. A kv-watch input is refused (`config.go:167-171`), and so is an enabled entity rule
  (`processor.go:175-196`; spec `rule-processor` "Only what an input can feed is accepted").
- PR 9 built a run state with a run context, keyed lanes, halt and drain (`delivery.go:47-89`, `:146-166`,
  `:254-294`). PR 7's `evaluate` is already entity-aware: it takes the entity, revision and bootstrap
  (`evaluation.go:23-33`, `:76-85`, `:185-208`).
- The pin's watcher keeps its own copy of the startup wait, bootstrap latch, heartbeat, publisher and gauges
  (F2). `readiness.go` does not compile on main (§ 3). The pin turns evaluation off for the whole process on one
  damaged value (F3).
- `graph/follower` is main's single `ENTITY_STATES` watch with readiness. Four components already use it
  (ledger `:4706-4708`). `pkg/graphview` is the shared view over one watch (ADR-081).
- The forwards on #789 bind this change (§ 15): bootstrap admission and the transient retry, permanent failure,
  the fence and ruling item 4, the four config keys, the tests that need entity input, and joining PR 9's run state.

## Goals / Non-Goals

Goals: entity rules fire on `ENTITY_STATES` changes, with restart recovery, deletes, damage and readiness, on PR 9's
run state, inside ADR-094's boot-fixed envelope.

Non-goals:

- cron (PR 11, #790) and hot reload (PR 12, #791);
- the owner lane (D13);
- several replicas of one pack (D12);
- readiness readers (#635).

## Decisions

**D1. Who holds the watch, the readiness envelope and damaged entities.**

- (a, recommended) The rule processor is a `graph/follower` plug-in.
  - One keys-only `WatchAll` (`follower.go:251`).
  - Deliver picks the enabled entity rules whose pattern matches the key and submits to the lane (D8). The lane
    calls `Complete` when its work is done and `ReportDamaged` for a value it cannot read (D10).
  - The startup wait, envelope, heartbeat, lost feed and `Stuck` all come from the follower.
  - One addition to the follower: an entry carries a field saying it was delivered before the end-of-replay marker
    (`follower.go:266-275`), because rule needs to know which deliveries are bootstrap. It is new exported
    surface, with one production reader (D7) and a spec delta.
  - Cost: a field and its test in `graph/follower`. The pin's ~600 lines of watcher and readiness code are not
    carried.
  - Blast radius: `processor/rule`, plus `graph/follower`'s entry, which the other plug-ins ignore.
- (b) A `pkg/graphview` view. It does not fit: a view coalesces to a display tick and serves the current state to
  subscribers (`pkg/graphview/doc.go:1-15`). It has no per-revision completion, no `GRAPH_STATUS` publisher and no
  bootstrap target. Rule's work is per revision (the record guard, bootstrap recovery), which is the follower's
  contract. This answers #477 for rule: no.
- (c) Rewrite the pin's watcher against main. That makes a new duplicate owner (F2), outside Bounded port scope.
- (d) Give the follower a key filter. That changes ADR-108 D4 ("one `WatchAll`"). It forecloses nothing now: the
  rule filters in Deliver.
- Proof: `TestEntryMarksReplay` (follower, NATS), `TestEntityRuleFiresOnEntityWrite`.

**D2. One spelling of the watch set, and the entity input.**

- (a, recommended) The enabled rules' `entity.pattern` values are the filter.
  - The entity input is exactly one kv-watch input of `ENTITY_STATES` with no key filter and no history, as
    graph-index requires (`processor/graph-index/config.go:44-56`).
  - `entity_watch_buckets` stays refused as an unknown key (PR 8).
  - Refused at construction, naming the port or the rule: an enabled entity rule with no entity input; a kv-watch
    input of another shape; a second kv-watch input; a kv-watch input when the pack has no entity rule at all.
  - A pack whose entity rules are all disabled keeps its watch. The watch belongs to the boot envelope, which
    ADR-094 fixes (`094-…md:88-92`). PR 12's hot activation of an entity rule then changes only the filter, never
    the watch, so it stays inside ADR-094.
- (b) Keep `entity_watch_buckets`, and refuse an enabled rule its patterns cannot reach. The author keeps writing
  every pattern twice, which semteams cross-checks by test today (§ 9). PR 12 would have to change the watch set,
  which ADR-094 forbids.
- (c) Use the port's `Keys` as the set. It is a third spelling, with the same ADR-094 conflict.
- Proof: `TestEntityInputAdmission`, `TestDeclarePortsMatchesConstruction` (updated).

**D3. The entity message (a change to the approved plan, for the judge).**

- The split plan moves `entityStateToMinimalMessage` to a registered payload (`split.md:20`, `:80-82`). Its only
  reader was `ExecuteEvents` (pin `message_handler.go:206`), which owner decision 1 dropped (F4).
- (a, recommended) Do not build it. The ledger `adapt` item records the reason: no reader after decision 1.
- (b) Register an `entity.state.v1` payload. It would be surface with no reader (surface audit (a)).
- Proof: none needed; the ledger row states it.

**D4. Keys only, re-read, and debounce.**

- (a, recommended) The watch is keys-only (`follower.go:97-101`), so it stays clear of #750 and the boot pending
  limit (`docs/boot.md:61-71`).
  - The lane reads the entity through `kvcatalog.OpenCatalogReader` and `Get`, and decodes it with
    `graph.UnmarshalEntityState(key, …)`. This is current truth (ADR-108 D4). The revision evaluated is the
    revision read.
  - A put whose read finds the key gone evaluates nothing and completes; the delete entry that follows does the
    work (D9).
  - `debounce_delay_ms` above 0 folds live keys in an `internal/cache.CoalescingSet` (`coalescing_set.go:74`). The
    batch submits each key once and completes its highest delivered revision. Bootstrap entries bypass it (pin
    `entity_watcher.go:812`).
  - The set's constructor error fails `Start`. Drain stops it with `Shutdown(ctx)` after the follower has stopped.
    Keys still pending are dropped: the next start's replay re-evaluates them, since a later revision passes the
    record guard.
- (b) Watch with values and apply them. That brings back #750 for semteams' near-whole-bucket set, and the
  delivered value can be older than the record.
- (c) Drop debounce. It has 0 uses in consumer configs, but it is admitted and documented surface.
- Proof: `TestEntityReadsCurrentState`, `TestDebounceFoldsUpdates`.

**D5. Start when `ENTITY_STATES` is absent.**

- (a, recommended) `follower.Open` waits within `startup_attempts` × `startup_interval_ms` (the same keys and
  defaults as the other followers), then `Start` fails, classified transient, and the cleanup releases what was
  built.
- (b) The pin's behaviour: log a Warn and latch degraded (F9). The component then runs without input, and only
  Health says so.
- Proof: `TestStartFailsWithoutEntityStates`.

**D6. Own-write skip.**

- (a, recommended) Not carried.
  - Main's writer drops the revision it wrote (`triple_writer.go:130-133`).
  - A rule that writes its own entity sees that write as a later revision. A while_true rule stops at the firing
    cap (`fire.go:119-120`, default 3); entry and exit do not repeat while the match is unchanged.
  - This changes pin behaviour: a rule now sees its own writes, bounded by the cap. Named for the judge, with #704.
- (b) Port it. The writer must return revisions, and it needs a TTL map and a sweeper (F13).
- Proof: `TestOwnWriteStopsAtCap`.

**D7. Bootstrap admission and the transient retry (PR 7's forward, a SHALL).**

- One evaluation runs a rule as bootstrap: the first delivery of a key marked as before the end of the replay. Any
  later delivery of that key in the same run is live. A key can appear twice in the replay (not promised either way,
  § 6 (b)).
- Retry: within that key's dispatch, a rule whose evaluation failed with no action attempted (`attempted()` false,
  `fire.go:88`) and an error classified transient is evaluated again alone, on the same admitted snapshot, with the
  same bootstrap flag.
  - Bound: at most three attempts in all, the second one second after the first, the third two seconds after the
    second. The lane is held up to about three seconds plus the evaluation time.
  - Then it is logged at Error and counted `exhausted`.
- A sibling rule that attempted an action is consumed for that snapshot, even if its save failed.
- A failure that is not transient is never retried: a lifecycle read that fails permanently (a decode error), an
  invalid rule, a conflict.
- Live updates follow the same retry rule, since nothing delivers them again.
- (b) No retry. A restart's recovery is lost on one transient lookup.
- (c) Retry the whole snapshot. Siblings would run twice.
- Proof:
  - `TestBootstrapRetryPublishesOnce`: rules A and B saved matching at revision 7; at bootstrap B's first lookup
    fails transiently and its second succeeds; A and B each publish exactly once.
  - `TestBootstrapAdmitsOnePerKey`: two replay deliveries of one key, one recovery.
  - `TestPermanentLookupNotRetried`.

**D8. Joining PR 9's run state.**

- Lanes (recommended: shared). Entity jobs go into PR 9's keyed pool on the entity ID (`delivery.go:168-205`).
  Entity rules and message rules never share a record (`processor.go:54-56`), but one entity stays in order across
  both inputs. A separate pool would mean a second drain and halt, which is the shape PR 9's forward rules out.
- Deliver runs on the follower's goroutine and blocks on a full lane. That is the backpressure on the watch; with
  keys only, the bytes held stay small.
- Completion: the lane calls `Complete(key, revision delivered)` only after its rules, actions, saves and
  notifications. `bootstrap_complete` therefore means "replayed and evaluated" (ADR-084 D2, via the follower).
- Halt: `haltIntake` (`delivery.go:146`) also ends the follower's run context. Jobs already queued start nothing
  (`runJob`), Health says why, and the envelope goes stale.
- Drain: `drain` first ends the follower's context and waits for `Run` to return (it stops the watch through
  `kvwatch.Stop` and joins its heartbeat, `follower.go:232-299`). Then it shuts down the coalescing set, then
  carries on with PR 9's order to `pool.Shutdown` and `cancel` (`delivery.go:254-294`). A `Stop` whose context
  ends first keeps everything for the next `Stop`.
- Firings and notifications reuse `announceFirings`, taking an entity in place of a message.
- Proof: `TestStopFinishesHeldEntityEvaluation`, `TestHaltStopsEntityInput`, `TestEnvelopeCompletesAfterEvaluation`,
  and the lifecycle suite with an entity input (its `Observe` lists the follower).

**D9. Deletes.**

- (a, recommended) A delete or purge entry is applied as delivered and never decoded (ADR-074 `:99-103`).
  - Each matching rule is evaluated with no entity: it does not match. A saved match fires `on_exit` (pin
    `message_handler.go:301-309`).
  - Then `DeleteAllForEntity` (`state_tracker.go:224-242`) removes every record of the pack for that entity,
    message rules' records included, as at the pin. This is declared in the spec.
  - #821 (a listing can miss a key written during it) does not bite here: the entity's lane serialises this pack's
    writers to its records in one process (D12). #821 stays open.
- (b) Remove only entity rules' records. Stale message-rule state would then outlive its entity.
- Proof: `TestEntityDeleteExitsAndClearsRecords`, and `TestDuplicateDeliveryFiresOnce` (D13).

**D10. Damage and Health.**

- A value `UnmarshalEntityState` refuses is reported with `ReportDamaged`, its rules are not evaluated, and the
  revision is completed. A valid write or a delete clears it (`damaged.go:18-38`).
- Health is `lifecycle.Health(halt, follower.Stuck()...)`: a lost feed, damaged entities, or a failed status read.
- This changes pin ADR-079 (D3 and Consequences `:38-46`, `:68-72`: the rule kill switch). The basis is the ADR-109
  amendment (`:5-11`) and ADR-074's port header (`:14-22`). Named for the judge.
- Proof: `TestDamagedEntitySkippedAndCleared`.

**D11. The readiness key and its gauges.**

- (a, recommended) Key `rule.<pack_id>` (ADR-088 D1: one key per producer). Two packs then never overwrite each
  other.
  - Pass no metrics registry to the follower, so no readiness gauges are registered. A gauge name cannot hold a
    pack ID (it may contain `=`), and the registry refuses the same gauge with different labels
    (`metric/registry.go:29-46`).
  - The envelope stays on `GRAPH_STATUS`. Nothing reads rule's gauges or its key (§ 5).
  - This changes ADR-066's gauge half for rule. Named for the judge.
- (b) Per-pack gauges with a `pack_id` label. This changes `graph/readiness`'s gauges for all producers.
- (c) One key `rule`, plus a service refusal of a second entity pack. That is new service surface, and it rules out
  multi-pack deployments.
- Proof: `TestReadinessPerPack` (two packs, two keys, each completing on its own).

**D12. Replicas of one pack.**

- (a, recommended) Declared, not enforced: run one copy of a pack that has entity rules. Every copy watches every
  entity and would run each action. Message inputs share their consumer; a KV watch shares nothing.
- (b) Refuse with a lease. That is new durable surface no consumer has asked for (semteams runs one instance).
- Proof: the spec and `entity-watching.md` state it.

**D13. The fence, the owner lane, generation and `UpdateWatchBuckets` (ruling item 4).**

- (a, recommended) None of them is carried.
  - The fence's cases were overlapping watchers and revision-0 deletes (pin `entity_evaluation_fence.go:211-227`).
    There is now one watch. Each (rule, key) is evaluated one at a time (`evaluation.go:181-183`), equal and lower
    revisions are skipped (`:82-85`), and a deleted entity has no record to exit from twice.
  - Generation and `UpdateWatchBuckets` exist only for a watch set that changes at runtime. ADR-094 fixes it at boot
    (F6), so even PR 12 has no allowed caller. ADR-088 D5's per-generation flag (kept as information,
    `109-…md:223`) is therefore one generation per process.
  - Item 4 for the owner lane passes to PR 11 or PR 12, whichever first has a submitter.
- (b) Carry the fence: 366 lines, its test fields removed.
- Proof: `TestDuplicateDeliveryFiresOnce`. The plug-in's deliver path is given the same revision twice, then two
  deletes; on_exit fires once.

**D14. Metrics.**

- (a, recommended) `semengine_rule_entity_updates_total{pack_id}` and
  `semengine_rule_entity_failures_total{pack_id,reason}`, with reasons set at each site: `exhausted`, `invalid`,
  `conflict`, `save`, `panic`, `damaged`.
- `firings_total` already counts entity firings. The pin's evaluation-duration, triggers, state-transition and
  debounce collectors are not carried; the debounce one was mislabelled (F12).
- (b) Port all five. Two would duplicate `firings_total`.
- Proof: `TestEntityMetrics`.

**D15. Split.** Three review units, about 1,000 production and 2,900 test lines written:

- A: input, readiness and lifecycle (D1, D2, D5, D8, D10, D11);
- B: evaluation (D6, D7, D9, D13, D14);
- C: debounce, docs and forwarded tests (D4, § 15 items 10 and 13).

The other way, two PRs, would ship an entity input with no recovery.

## Risks / Trade-offs

- An action held more than 30 s turns the envelope degraded (`follower.go:104-109`) until the action completes.
  Declared.
- A key evaluated from a newer read sets a higher saved revision. The intermediate delivery is then skipped, which
  is current-truth semantics: no rule sees a state that is already gone.
- Library statements (ADR-112) and how each is covered:
  - Keys-only entries keep delete markers and the end-of-replay marker: `TestKeysOnlyEntriesCarryNoValue`, at
    main's pin.
  - `Get` on a deleted key returns `jetstream.ErrKeyNotFound`: probed by `TestEntityReadsCurrentState`.
  - A key delivered once in the replay: not promised; D7 does not rely on it.
  - Key order across a watch: not promised (`follower.go:59-61`).
- semteams' watch covers nearly the whole bucket. Keys-only keeps it to headers; `docs/boot.md`'s list of readers
  gains the rule processor.

## Migration Plan

- semteams: delete `entity_watch_buckets` from `configs/flow-bootstrap.json:274-278` and
  `e2e-flow-bootstrap.json:239-243`, keep its kv-watch input, and rewrite `test/contract/flow_bootstrap_test.go:149-173`
  and `predicate_contract_test.go:600-625`, which check the deleted key. If it does nothing, boot fails naming the
  key.
- semboids: nothing.
- No stored-state migration: deployments start fresh.
- Merge order: after #761 if it lands first; the probes run at whatever nats.go main pins at merge time.

## Open Questions

- For the judge: D3 changes the approved plan; D6, D10 and D11 change pin or ADR behaviour (ADR-079, ADR-066); D1
  adds exported surface to `graph/follower`. Recommended answers as marked.
