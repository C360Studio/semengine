# Design: rule-core-05-state-actions

Pin: SemStreams `8b99efe9`, `processor/rule/`. Inventory `inventory.md` (base 1d63266c; main since moved to 32c14eca
by #792 and #795; nothing here shifted), probe `notes/inventory-probe.md`. Givens: target-shape § 2 and "Who
carries it"; PR 2 D3, D8; PR 3 D5, D6; PR 4 D2, D3, D6, D7; the split plan's PR 5 correction; the ruling on issue
350; ADR-110; ADR-111 Decisions 3, 5. Spec delta: `rule-actions`, `rule-definitions`. Readers: a cross-provider judge
first (task 1.2).

PR 5 makes the last five built-ins run: `update_kv`, `reconcile_predicates`, `lifecycle_transition`,
`lifecycle_complete`, `lifecycle_fail`. No lifecycle owner. Size (inventory § 1): 1,275 production pin lines carried,
16 not; tests ~2,070 carried, ~611 moved to PRs 8, 10, 12, 93 dropped. One PR in three review units (A, B, C: task
groups 2-4); two PRs (A with B, then C) buy nothing a unit boundary does not, since all three extend one executor.

## Decisions

**D1. Surface.** Framework API, contract line the deltas: `HandlerConfig.LifecycleActions bool` (D5, beside PR 4's
`TripleWrites`); `LifecycleManager` gains `TransitionWith`, `Complete`, `Fail`, `AssertRuleWritable` (PR 3 D5;
`pkg/lifecycle/manager.go:529`, `:774`, `:836`, `manager_query.go:511`); `kvcatalog.CheckGenericWrite` (D2). Not
exported: the pack's projection contracts reach the set only through the rule processor's own build (D4), since the
derivation has no reader outside the package; a set a product builds with `NewHandlers` holds none and refuses every
reconcile action at load. Unexported: the KV writer, the derivation, the target index, the handlers. Not carried:
`KVWriter` (F7), `projectionTarget.Predicates` (F8), `cloneProjectionContracts` (F2; `Contract.Clone` is the one
copy), the reconcile `ttl` (F12), the revision record (PR 10), `requireLifecycleManager`, the regex (F5), loggers and
Debug lines.

**D2. The guard is one check (#294; owner decision).** (a, recommended) `kvcatalog.CheckGenericWrite(bucket string)
error`: nil for a bucket no owner-only catalog row names, else classified invalid with today's wording
(`kvcatalog.go:316-329`). `IsFrameworkOwnedBucket` and `FrameworkOwnedWriteRefusal` go (no production caller; tests
retarget; `graph/README.md:195`, `kvcatalog.go:10-12`, `:26` and ADR-110 by an amendment line follow). Its three sites
are ADR-110 Decision 1's three: `update_kv`'s `Check` on a literal bucket, its `Run` after filling, and the KV writer
before it opens anything, so each is provable on its own. (b) keep the pair, called together at each site (F3). It
guards catalogued buckets only: `RULE_STATE` and `RULE_SCHEDULES` are not catalogued (inventory § 11), so PRs 7, 8
and 11 give them owner-only rows (§ 14). Proof: `TestCheckGenericWrite`, `TestBuiltinCheck`, `TestUpdateKVRun`,
`TestKVWriter`.

**D3. `update_kv` (bucket rule: owner decision).** The executor takes a KV writer, required (PR 8 builds it over its
NATS client, as the pin did, `processor.go:668`), so no write is a logged success (F11). The handler fills `bucket`,
`key` and every string of `payload` with the one scan, an unfilled token failing (PR 4 D7; pin wrote token text, P2);
refuses an empty bucket or key at load; checks the filled key with `natsclient.ValidateKVLiteralKey` (AGENTS.md § 2;
pin passed `a b*>`, P2); merges top-level keys through `KVStore.UpdateJSON` (`natsclient/kv.go:487`) or overwrites with
`Put`. (a, recommended) must-exist: `GetKeyValueBucket` (`natsclient/client.go:1609`), never create; it keeps a handle
only for buckets that exist (F10). (b) the pin: create on first write, History 5 (P7), so a typo or a message-filled
name makes a bucket no reader watches. 0 product uses. Proof: `TestUpdateKVRun` (stand-in writer), `TestKVWriter`.

**D4. Projection contracts and `reconcile_predicates` (retry: owner decision).** One decode of a reconcile body, in
the reconcile file, serves `Check`, `Run` and the derivation (target-shape). `projectionContracts(defs, declared)`
keeps the pin's rules (`projection_derivation.go:31-50`; P5). Changed: the pin reports the first refusal in input
order (`:52-80`); this one sorts and reports the least by rule ID, list, position, so the result does not depend on
rule order (the generated check's law). The processor's set holds the effective contracts and the target index;
`Check` refuses a target outside them (`processor.go:1512-1525`); built once, a hot-reloaded rule meets the boot-time
contracts (`processor.go:434-440`). Derivation and `Load` need no reconciler. The executor takes
`projection.PredicateReconciler` (built by `service.ConfigureRulePackMutations`, `service/rule_pack_bind.go:94-101`)
and refuses a reconciler with no contracts, as the pin's setter did (`processor.go:469-471`), and, a change, contracts
with no reconciler, which the pin found only at fire (P1): a composition root that skips the binding fails at `Start`.
`Run`: subject as a triple action's; a raw empty `object` clears the group, else one statement, a whole token keeping
its type, an unfilled one failing (P4); source `rule_engine`, time, confidence 1, trace ID the rule ID; request ID
`rule:<rule>:<entity>:<iteration>:<cap key>`, built from the cap key as PR 2 D8 commits, so a redelivered or retried
write keeps it (ADR-111 Decision 5); the client stores it as each statement's `Context`
(`pkg/projection/mutation_client.go:371-373`), part of triple identity, so it carries the loaded action's key (the
executor's `run` is handed it). `ttl` refused at load (PR 4 D6). Only `rule_engine`'s statements change
(`projection-mutation` spec); the pin replaced every writer's (PR 4 P8). Retry: (a, recommended; judge, PR #796 comment
7257755453) only a revision conflict known to have committed nothing re-sends the same request, never refilled (the
pin's no-replay test holds), for five attempts total (`replaceAttempts`, `triple_writer.go:23`); a commit-unknown
error returns at once, unretried (ADR-110 D2, ADR-111 D3). The loop is not
`tripleWriter.reconcile` (`:108-143`), which reads exactly and rebuilds its statements from that read; here the client
reads and the statements stay fixed. ADR-091's no-retry yields as for PR 4. Trigger: semteams' `autoresearch/04a`-`05`
reconcile a run-loop entity other rules and the lifecycle manager write. (b) one attempt. Proof:
`TestProjectionContracts`, `TestReconcileCheck`, `TestReconcileRun`, `TestReconcileAction` (integration).

**D5. Lifecycle actions (owner decision).** (a, recommended) the executor takes the manager once; with
`LifecycleActions` off the three types' `Check` refuses, saying the rule processor has no lifecycle manager (split plan
correction), so before PR 8, and with no manager registered, such a rule is refused at load. The executor refuses the
switch on with no manager and a manager with it off (`executor.go:38-41`); the built-ins reach it privately (PR 4 D2).
PR 8 sets the switch when registration hands a manager; PR 7 fills `ec.Lifecycle` from it. (b) read `ec.Lifecycle` at
fire: a missing manager is found when a rule fires (P1). Behaviour: the context's entity, required; `workflow`,
`phase`, `reason`, each string value of `set` and a typed entry's string `value` fill with the one scan, an unfilled
token failing. Changed: the pin left the transition's reason unfilled (F9) and `set` values' tokens as text
(`actions_lifecycle.go:225-253`); no product rule uses `set` or a token in a reason. An empty phase or fail reason is
refused; with no `workflow` the manager's lookup names it; `set` keys pass `AssertRuleWritable` first and apply in
`TransitionWith`'s one update (ADR-047); source `rule`. Proof: `TestLifecycleActions` (the pin's 19, rewritten),
`TestBuiltinCheck`, `TestNewActionExecutorRefuses`, `TestLifecycleTransitionAction` (integration).

**D6. Records (owner decision).** (a, recommended) ADR-047, 049 and 056 are not ported as files, reversing PR 3's
"ported in PR 5" (PR 3 design.md:107): 047's substrate was reversed by 049, 049 governs `pkg/lifecycle` (ported
without it), 056 is superseded by ADR-091. Their rule-side decisions become requirements: 047's shapes and one-update
`set`; 049's rule-to-manager path; 056 v6.1's pack contracts without owner claims. Kept: ADR-110 D1, D2; ADR-111 D3,
D5; ADR-104; ADR-074. Changed: 047's "no `$now`" (PR 3 D6, ruled); 091's no-retry (D4); load-time lifecycle refusal;
filled reason and `set` (D5); no bucket creation (D3); rule-only reconcile. (b) port ADR-047 with a change note.

**D7. Shape sweep.** Required: F2, F3 (#294), F5 and F9 (PR 4 D7), F7, F10 (D3; fail closed), F11, F12 (PR 4 D6),
F13 kept (PR 2 D8). Dropped, no reader: F8. Optional, kept: F1 (moving it widens `pkg/lifecycle`), F6; F4 collapses
into the one decode. Generated checks: the derivation's rule-order law, seed recorded; the rest are examples
(`notes/2.1.md`).

## Adopters, issues, merge order, risks

From PR 8, semteams and semboids hand the lifecycle manager to the registration or lifecycle rules are refused at boot,
naming the cause; semteams keeps its declared envelope and its `ConfigureRulePackMutations` call; its two fakes embed
`LifecycleManager`, so they gain the methods with no edit; a reconcile retries; a KV write needs an existing bucket.
`Closes #294`. #350: a reconcile goes through the projection client, so a future contract opt-in reaches it, but
derived contracts never opt in; lifecycle `set` and phase writes go through the manager and stay unchecked, as PR 4's
ruled decision says. Named, no closing keyword: #25, #787, #141, #196, #195, #704, #24, #9. #795 merged first; PR 5
edits `syntax.md` on top. Risks: `NewHandlers` and the executor gain settings (17, 6 callers); an exported interface
widens; five conflicts on a busy entity fail the action.
