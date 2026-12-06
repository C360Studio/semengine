# Inventory: rule-core-05-state-actions

base: 1d63266cbb695f446a6d150ad5fd7bb416166d8a (claim commit on `claude/rule-core-05-state-actions`, an empty commit on
origin/main 1164f4fe1d93d462be10ae5ef069c7bd2324d786; draft PR #796). Since then main is 32c14eca (#792, review
policy; #795, `syntax.md`), merged into the claim; no pin here moved (`syntax.md:211`, the reconcile key row, re-read).
Probe evidence: `notes/inventory-probe.md`. Pin
copy: `git archive 8b99efe9` of the local SemStreams clone, unpacked to a scratch directory (local only). Consumers
read at their local heads: semteams c8571b341085c120bedd6b0a17e8ee2dfa8edfcc (2026-11-10), semboids
37dbdb088438a2601c8556d012ab2c33bec85da2 (2026-10-01); their action counts equal PR 4's at the commits it read
(`lifecycle_transition` 9, `reconcile_predicates` 6), so the counts below are not stale for these types.

Question: what PR 5 of the rule-core split carries ("`reconcile_predicates` and projection contracts; `update_kv` with
its load check and write guard; `lifecycle_transition`, `_complete`, `_fail`", `archive/2026-11-25-design-rule-core-
split-plan/split.md` row 5), against the target-shape page (`archive/2026-11-25-design-rule-core-target-shape/
design.md` § 2 and "Who carries it": "PR 5: pack-wide projection-contract derivation, where only
`reconcile_predicates`' own code decodes its body"), PR 2's handler set (`archive/2026-11-25-rule-core-02-definitions/
design.md` D3: "Its arguments grow in PRs 4 and 5 by what built-in checks read from configuration"), PR 3 D5 (the
lifecycle interface gains "the four its actions call" in PR 5), PR 4's executor and outputs (`archive/2026-11-28-rule-
core-04-graph-actions/design.md` D2, D3, D6 "PR 5 likewise", D7), and the split plan's PR 5 correction (`split.md`:
"the write-guard pair is read from `graph/kvcatalog` [build; #294]. A `lifecycle_*` action with no manager fails at
fire time (`actions_lifecycle.go:12-14`); it is refused at load instead").

Track: `design`. Lifecycle owner: none. Nothing carried has `Start` or `Stop`; the lifecycle suite does not apply.

## 1. Size (measured, `sed -n a,bp | wc -l` at the pin)

| Production file | Lines | Carried (rewritten) | Not carried here |
| --- | --- | --- | --- |
| `actions_lifecycle.go` | 422 | 422 | 0 (`:394-422`, the JSON field index, kept or replaced per F1) |
| `kv_writer.go` | 131 | 131 | 0 (the cache, logger and create path change per D3) |
| `projection_derivation.go` | 339 | 339 | 0 |
| `projection_targets.go` | 133 | 117 | `:66-81` `cloneProjectionContracts` (16), replaced by `Contract.Clone` (F2) |
| `actions.go` `:1313-1435` reconcile | 123 | 123 | 0 (`:1424-1426` the revision record goes to PR 10) |
| `actions.go` `:2250-2339` update_kv | 90 | 90 | 0 |
| `config_validation.go` `:382-386` | 5 | 5 | 0 |
| `processor.go` `:1508-1555` reconcile target check | 48 | 48 | 0 |
| **total** | **1,291** | **1,275** | **16** |

`processor.go:430-482` (`ProjectionBindings`, `PreflightProjectionMutations`, `SetPredicateReconciler`) and
`rule_loader.go:103-147` (`prepareInitialRules`) are the processor's and stay with PR 8. `actions.go:504-532`, the
pin's `LifecycleManager`: PR 3 carried two of its eight methods; PR 5 adds four (`:510-512`, `:519`); `Get` and
`Create` (`:522`, `:526`, ADR-053 agent runs) are not carried.

| Test file | Lines | Carried | Moved | Dropped |
| --- | --- | --- | --- | --- |
| `actions_lifecycle_test.go` | 723 | 680 | 0 | `:193-235` fake `Get`, `Create`, `Transition` (43) |
| `actions_reconcile_test.go` | 445 | ~369 | `:98-108` and the tracker asserts of `:306-321` (~25) to PR 10; `:394-426` (33) to PR 12; `:428-445` (18) to PR 8 | 0 |
| `projection_derivation_test.go` | 486 | `:1-299`, `:440-486` = 346 | `:300-355`, `:413-438` (82) to PR 8; `:357-411` (55) to PR 12 | 0 |
| `entity_suffix_index_ownership_test.go` | 114 | 114, rewritten (no `ENTITY_SUFFIX_INDEX` on main) | 0 | 0 |
| `operational_bucket_ownership_test.go` | 82 | 82 | 0 | 0 |
| `shared_config_bucket_ownership_test.go` | 180 | 180, rewritten (`semengine_config_` family) | 0 | 0 |
| `actions_test.go` `:2830-3128` | 299 | 299 | 0 | 0 |
| `config_projection_test.go` | 311 | 0 | 311 to PR 8 (`Config`, `pack_id`) | 0 |
| `projection_bindings_test.go` | 87 | 0 | 87 to PR 8 (`Processor` methods) | 0 |
| `lesson_lifecycle_config_test.go` | 50 | 0 | 0 | 50 (an agentic lesson pack, `vocabulary/agentic`, not carried) |
| **total** | **2,777** | **~2,070** | **~611** | **93** |

Carried pin lines, production plus test: 1,275 + ~2,070 = ~3,345, over the 3,000-line guide (the split plan estimated
1,310 + 2,918; `actions_test.go`'s PR 5 range measures 299, not ~440). One package, no lifecycle owner; the design
states the split.

## 2. Pin probe (commands and output in `notes/inventory-probe.md`)

- The pin's 67 PR 5 tests pass under `-race` and five shuffled runs at one CPU (seed 1795961586305126000); 0 sleeps,
  0 skips, 0 build tags in the carried test text.
- P1: with nothing to write through, `update_kv` returns nil and writes nothing; `lifecycle_*` and
  `reconcile_predicates` fail at fire with a wiring message.
- P2: `update_kv` writes an unfilled payload token and an unfilled key token as their own text, writes to a bucket
  named `$message.missing` when the bucket token does not fill, and passes the key `a b*>` to the writer; a bucket that
  fills to `ENTITY_STATES` is refused at fire, and the literal at load.
- P3: `reconcile_predicates` with `ttl: "1h"` sets `ExpiresAt` an hour out; source `rule_engine`; request ID
  `rule:<rule>:<entity>:<iteration>:<cap key>`.
- P4: an unfilled reconcile object is sent as its own text.
- P5: derivation with no reconcile action gives no contracts; a declared empty envelope refuses a pack with one; a
  firing-entity subject on a rule with no entity pattern needs a declared envelope.
- P6: an unfilled lifecycle phase fails the action (a regex over the filled text, `actions_lifecycle.go:214`).
- P7 (integration): the KV writer creates an absent product bucket (History 5) on a put; it refuses `ENTITY_STATES`
  before creating anything.
- Pin reconcile mismatch: one request, no retry (`actions_reconcile_test.go:390`, `require.Len(t, replacer.requests,
  1, ...)`).
- Context in carried production code: no struct field of type `context.Context`; `context.Background`, `TODO`,
  `WithoutCancel`: 0. Nil default: `kv_writer.go:38-40` — `if logger == nil { logger = slog.Default() }`; swallowed
  constructor error: `kv_writer.go:41-46` — a failed `cache.NewSimple` becomes a no-op cache.
- Test-side compile drift: every carried test builds `Action` Go literals with the pin's fields (`Bucket`, `Key`,
  `Payload`, `Merge`, `Workflow`, `Phase`, `Reason`, `Set`, `ProjectionContract`, `ProjectionGroup`, `Predicate`,
  `Object`, `TTL`, `Subject`), which main's `Action` does not have (`processor/rule/action.go:67-95`) and `Load`
  refuses; they call `NewActionExecutor`, `NewActionExecutorComplete`, `SetLifecycleManager`, `SetPredicateReconciler`,
  `setProjectionTargets`, `Execute` and `ValidateDefinition`, none on main; `mockKVWriter` implements the exported
  `KVWriter`; the pin's `fakeLifecycleManager` collides by name with main's
  (`processor/rule/lifecycle_substitution_test.go:59`); `projection.MutationReceipt.Commit`
  (`actions_reconcile_test.go:310`) is gone on main (`pkg/projection/mutation_types.go:89-92`, no commit field);
  `gtypes.IsFrameworkOwnedBucket` and `SpecFor` move to `graph/kvcatalog`; `ENTITY_SUFFIX_INDEX` and
  `semstreams_config_` name no bucket on main (`graph/constants.go`, `BucketSemEngineConfig = "semengine_config"` at
  `:65`).

## 3. Category 1: the claimed gap

- "The five types PR 5 brings run": absent. `processor/rule/builtin_run.go:62` — `return errs.Classified(
  errs.ErrorInvalid, fmt.Errorf("running %s actions is not supported yet", h.actionType))`; proved by
  `executor_test.go:274`.
- "The write guard is read from `graph/kvcatalog`": the pair exists with no production caller.
  `graph/kvcatalog/kvcatalog.go:228` — `func IsFrameworkOwnedBucket(bucket string) bool {`; `:316` — `func
  FrameworkOwnedWriteRefusal(bucket string) string {`. `git grep -n 'IsFrameworkOwnedBucket\|
  FrameworkOwnedWriteRefusal' -- '*.go'` outside `kvcatalog.go`: tests only, and the comment `graph/constants.go:64`.
- "A one-check guard": absent (`git grep -n 'CheckGenericWrite\|GenericWrite' -- '*.go'`: 0).
- "Load refuses a lifecycle action with no manager": absent; `builtin.go:31-33` check body keys only.
- "Load checks a reconcile target": absent; `builtin.go:29` — `ActionTypeReconcilePredicates: {"subject",
  "predicate", "object", "ttl", "projection_contract", "projection_group"},`, no target check.
- "Projection-contract derivation": absent (`git grep -n -i 'derive.*contract\|projectionTarget' -- processor/rule`: 0).
- "A KV writer for actions": absent in `processor/rule` (`git grep -n -i 'kvwriter\|kv_writer' -- processor/rule`: 0).

## 4. Category 2: every current spelling

- **The write guard's predicate and wording:** `kvcatalog.go:225-231` (`IsFrameworkOwnedBucket`, `Write ==
  WriteOwnerOnly`), `:316-329` (`FrameworkOwnedWriteRefusal`, the one wording). At the pin, three call sites spell
  the pair (`config_validation.go:382-386`, `actions.go:2264-2266`, `kv_writer.go:86-89`). Every catalog row is
  owner-only on main: `kvcatalog.go:68` (the `owned` helper) and `:155` (`semengineConfig`) are the only `Write:`
  lines, so "catalogued" and "framework-owned" name the same set today.
- **The lifecycle manager the rule package names:** `processor/rule/lifecycle_substitution.go:31-37` — `type
  LifecycleManager interface {` with `LookupByEntityID` and `GetWorkflowDefinition`; field
  `execution_context.go:48` — `Lifecycle LifecycleManager`. Main's `*lifecycle.Manager` has the four PR 5 calls:
  `pkg/lifecycle/manager.go:529` (`TransitionWith`), `:774` (`Complete`), `:836` (`Fail`),
  `manager_query.go:511` (`AssertRuleWritable`); the source `participant.go:82` — `TransitionSourceRule
  TransitionSource = "rule"`.
- **A JSON field index over a participant struct:** pin `actions_lifecycle.go:394-422` (`buildJSONFieldIndex`,
  `jsonNameForField`, "Mirrors the shape pkg/lifecycle/tags.go uses ... kept local here to avoid widening
  pkg/lifecycle's exported surface"); main `pkg/lifecycle/tags.go:325` — `func jsonNameForField(field
  reflect.StructField) string {` (unexported).
- **Copying a projection contract:** pin `projection_targets.go:66-81` `cloneProjectionContracts`; main
  `pkg/projection/contract/contract.go:75` — `func (c Contract) Clone() Contract {`, used by
  `service/rule_pack_bind.go:129`. The pin has no `Clone` (`grep -n 'func (c Contract) Clone' pkg/projection/...` at
  the pin: 0), so carrying the helper adds a second spelling.
- **Checking a reconcile action's selectors:** pin `projection_derivation.go:104-118` and `projection_targets.go:84-95`
  check the same four fields (contract, group, predicate present; predicate literal).
- **Refusing an unfilled token:** main, one scan (`builtin_run.go:146-153` `fill`, over `execution_context.go:167`);
  pin lifecycle actions use `unresolvedTemplateVarRe` (`actions_lifecycle.go:214`), which main does not have
  (`git grep -n unresolvedTemplateVarRe`: 0); pin `update_kv` and reconcile keep unfilled text (P2, P4).
- **Substituting a nested value:** pin `actions.go:2309-2339` (payload: strings at any depth) and
  `actions_lifecycle.go:225-253` (`set`: top-level strings and a typed op's `value`).
- **Retrying a conditional replace on a revision mismatch:** main `processor/rule/triple_writer.go:116-143` (five
  attempts, commit-unknown returns at once); `pkg/lifecycle/manager.go:739-766` (`UpdateFromOperator`,
  `updateRetries`, 5 at `:509`); the projection client does not retry (`pkg/projection/mutation_client.go:168-200`).
- **Opening a product KV bucket:** create-or-open `natsclient/client.go:1558` — `func (m *Client)
  CreateKeyValueBucket(...)`; must-exist `:1609` — `func (m *Client) GetKeyValueBucket(ctx context.Context, name
  string) (jetstream.KeyValue, error) {`; catalog reader seam (never creates) `kvcatalog.go:295`.
- **A KV key check:** `natsclient/kv_key_contract.go:118` — `func ValidateKVLiteralKey(key string) error {`; the
  pin's `update_kv` checks none (P2).
- **The reconcile request's source:** `graph/sources.go:21` — `SourceRule = "rule_engine"`; the projection client
  sends `Metadata.Source` as the request's source and replaces only that source's statements
  (`openspec/specs/projection-mutation/spec.md:41-44`). The pin's graph request had no source (PR 4 inventory F6; pin
  `graph/mutation_requests.go:27-34`), so a pin reconcile replaced every writer's statements (PR 4 probe P8).

## 5. Category 3: adjacent claims

- Open PRs (`gh pr list --state open`, 10, files read for each): #796 (this claim, 0 files). #795
  (`processor/rule/docs/syntax.md`, one sentence on `.value`) merged first (32c14eca); PR 5 edits that file's key table
  (`syntax.md:211`) on top. #793 and #794 (drafts; `openspec/changes/fix-756-nan-compare/`,
  `fix-757-list-operators/`; their code is `processor/rule/expression`, which PR 5 does not touch). #792
  (`.agents/review-policy.json`), #760-#764 Dependabot (`go.mod`/`go.sum`, `package*.json`, two workflows): no shared
  file; #761 bumps nats.go, under which PR 5's integration tests would run.
- Specs: `rule-actions` (`openspec/specs/rule-actions/spec.md:52-64` the executor's constructor, `:179-201` the
  retry rule, `:217-228` unfilled names); `rule-definitions` (`:76-91` the handler set, `:121-148` built-in checks);
  `projection-mutation` (`:41-55` a reconcile names its source); `rule-pack-identity` (the pack ID, PR 8's).
- Ledger: `docs/admission-ledger.yaml:5269` — `- source_path: processor/rule`; `:5245` `processor/rule/docs/actions.md`
  (`known_risks`: "Not carried: update_kv (PR 5)"); `:2396` `pkg/projection`; `:2437` `pkg/lifecycle`; the
  `graph/kvcatalog` row. Coverage: `scripts/cover-check.sh:78` — `"processor/rule merged"`; `:33` —
  `"graph/kvcatalog merged"`.
- Main's binder: `service/rule_pack_bind.go:16-20` (`ProjectionBinder`: `ProjectionBindings`,
  `PreflightProjectionMutations`, `SetPredicateReconciler`), `:79-105` (`ConfigureRulePackMutations` builds one
  `projection.MutationClient` per pack with contracts, `:91-93` skips a pack with none), `:110-141` (preflight every
  binder before reading any binding). semteams calls it (`cmd/semteams/main.go:235`).
- Accepted commitments that bind PR 5: target-shape § 2 (the executor built once in `Start` after main injects the
  reconciler; the Processor keeps `SetPredicateReconciler`; built-in handlers built from config, not live dependencies,
  so preflight, `Config.Validate` and `SaveRule` check before the executor exists); PR 2 D3 (`NewHandlers`' arguments
  grow by configuration); PR 3 D5 (`LifecycleManager` gains the four calls); PR 3 D6 (`$now` stays against ADR-047,
  whose port "names the change"); PR 4 D2 (built-ins reach private writes by asserting the framework's outputs), D6 ("PR
  5 likewise": a setting nothing acts on is refused), D7 (an unfilled name stops a built-in); PR 2 D8
  (`archive/2026-11-25-rule-core-02-definitions/design.md:89-91`: "The reconcile request ID (PR 5,
  `actions.go:1394-1400`) is built from the key ... so a redelivered write keeps its key (ADR-111 Decision 5)"); split
  plan PR 5 correction (above); #350 ruling "the projection client only, for now" (split plan § Issues).
- Consumer use (symbol level, `git grep` at the heads above):
  - semteams: `lifecycle_transition` 8 (`configs/rules/agent-run/02`, `03`, `04`, `04b`, `09`, `11`, `12`, `13`; keys
    `workflow`, `phase`, `reason`; no `set`; no reason holds a token); `reconcile_predicates` 6
    (`configs/rules/autoresearch/04a`, `04b`, `04c` x2, `05` x2; every one names `projection_contract`,
    `projection_group`, `predicate`; 4 a templated `subject`, `$entity.triple.agent.lineage.run-loop-entity-id`; one
    with no `object`, a clear; none `ttl`); declared envelope `configs/flow-bootstrap.json` and
    `e2e-flow-bootstrap.json` `components.rule.config`: `pack_id: semteams`, one contract
    `autoresearch.run-projection`, pattern `*.*.chain.agent.execution.*`, four reconcile groups. Test fakes embed
    `rulepkg.LifecycleManager` (`cmd/semteams/approvalpause/rule_order_test.go:24`,
    `test/contract/autoresearch_reply_integration_test.go:42`); the first implements `TransitionWith` (`:55`).
  - semboids: `lifecycle_transition` 1 (`configs/rules/zone-steering/predator.json`: `workflow: flock.boid`, `phase:
    culled`); sets `Dependencies.LifecycleManager` (`cmd/semboids/main.go:200`).
  - `update_kv`, `lifecycle_complete`, `lifecycle_fail`, `set`: 0 in either product's configs (python over
    `configs/**/*.json`). semsource: no rules.

## 6. Category 4: who each name is for

| Name | Pin production readers | Consumer readers | Disposition basis |
| --- | --- | --- | --- |
| `KVWriter` (exported interface) | the executor's field (`actions.go:540`); one implementer, `natsKVWriter` | 0 | surface audit (a): no outside reader |
| `newNATSKVWriter` | `processor.go:668` | — | plumbing; PR 8 builds it |
| `LifecycleManager`'s four action methods | `actions_lifecycle.go:69`, `:83`, `:113`, `:148`, `:189` | semteams' two fakes embed the interface | PR 3 D5 |
| `deriveEffectiveProjectionContracts`, `buildProjectionTargetIndex`, `projectionTargetIndex.resolve` | `rule_loader.go:125-134`, `processor.go:1516`, `actions.go:1334` | 0 | plumbing for PR 8's preflight and the reconcile check |
| `ProjectionBindings`, `PreflightProjectionMutations`, `SetPredicateReconciler` | `service` (`rule_pack_bind.go:16-20`) | semteams through `service.ConfigureRulePackMutations` | PR 8 (Processor methods) |
| `IsFrameworkOwnedBucket`, `FrameworkOwnedWriteRefusal` | the three rule sites | 0 | #294 decides the shape |
| New: one guard check returning an error (if chosen) | — | — | plumbing: the two rule sites (#294's own example, `CheckGenericWrite(bucket) error`) |
| New: `HandlerConfig` lifecycle switch and projection contracts | — | a product checking packs with `Load` (PR 2 D1) | framework API; contract line: the rule-definitions delta |

## 7. Category 5: problem shapes and nearest instances

- **A dependency the set may lack, refused at load and checked against the executor:** `builtin.go:82-85` (triple
  writes off refused at load) and `executor.go:38-41` (set and writer must agree). Adopt for the lifecycle manager and
  the reconciler.
- **Bounded retry of a conditional replace that committed nothing:** `triple_writer.go:116-143`. Adopt if reconcile
  retries.
- **A refusal returned as one classified error:** `natsclient/kv_key_contract.go:118` (`ValidateKVLiteralKey`),
  `pkg/types/entity_id.go:149` (`ValidateEntityID`). A predicate plus a wording string (the pair) is the only
  instance of the other shape in the tree.
- **Must-exist acquisition that never creates:** `kvcatalog.go:295` (`OpenCatalogReader`), `natsclient/client.go:1609`.
- **A pack-wide check before per-rule load:** `service/rule_pack_bind.go:110-141` (preflight all, then bind).

Adoption sweep (a one-check guard, if chosen): production code writing a bucket named at run time or by
configuration (`git grep -n '\.CreateKeyValueBucket(\|\.GetKeyValueBucket(\|NewKVStore(' -- '*.go' ':!*_test.go'`):
every hit names its own catalog bucket or reads only (`service/message_logger_*`); none is a generic writer. No
other adopter; no tracking issue.

## 8. Category 6: the pin's decision records for the carried files

Searched: the carried ranges' ADR references (`grep -o 'ADR-[0-9]\{3\}'`: ADR-047 2, ADR-056 1); every pin ADR for
`update_kv|reconcile_predicates|kv_writer|IsFrameworkOwnedBucket|FrameworkOwnedWriteRefusal|lifecycle_transition|
lifecycle_complete|lifecycle_fail|projection_contract|ProjectionBindings|PredicateReconciler` (031, 040, 047, 049,
053, 054, 055, 056, 074, 097, 104), then records whose titles name graph writes or lifecycle (091, 110, 111).

- **ADR-047, lifecycle harness substrate** (pin, status "SUPERSEDED by ADR-049" for its bucket substrate): § "Rule
  engine extensions" (`047-…md:309-345`) decides the three action types, the `lifecycle_transition` shape, `set` as a
  literal or a typed op applied "inside a single `Manager.Update` closure", the `$entity.lifecycle.*` names (PR 3), and
  "No `$now` substitution" (`:373`). Governs `actions_lifecycle.go` (cited at `:1`, `:67`).
- **ADR-049, harness over `ENTITY_STATES`** (pin): "Rule fires `lifecycle_transition` → `Manager.Transition`"
  (`049-…md:72`); the rest governs `pkg/lifecycle`, ported without the record (ledger `pkg/lifecycle` row).
- **ADR-053, agent-run substrate** (pin): run phase changes use the declared `lifecycle_transition` action
  (`053-…md:143`, `:169`); its `Get`/`Create` mint path leaves with `publish_agent`.
- **ADR-056, authoritative semantic state** (pin, superseded in full by ADR-091, `091-…md:9`): § v6.1 makes a rule pack
  a projection producer with `projection.Contract`s and an owner `rule-pack.<pack-id>` (`056-…md:51-83`); Decision 3
  is cited for "clear vs replace on the raw object" (`actions.go:1316`).
- **ADR-091, mutation authority without semantic ownership** (pin): no ownership claims; "Rule reconcile performs one
  exact read and one mutation request. It surfaces `revision_mismatch` and `commit_unknown` without automatic retry"
  (`091-…md:99-100`).
- **ADR-110, the write seam** (`docs/adr/110-write-seam.md`): Decision 1, "a rule `update_kv` naming such a bucket is
  refused at load, execution and acquisition ... it returns with the rule processor" (`:69-72`, naming
  `IsFrameworkOwnedBucket` at `:69` and `:146`); Decision 2, callers keep a bounded re-read and retry (`:79-91`), bound
  to framework-owned buckets (Decision 7, `:145-146`).
- **ADR-111, durable execution primitive** (`docs/adr/111-…md`): Decision 3, a commit-unknown is never retried.
- **ADR-104, unique platform authority** (`docs/adr/104-…md:102-112`): the config family is owner-only so no rule
  `update_kv` can overwrite the identity record.
- **ADR-074, canonical predicate contract** (`docs/adr/074-…md:86-87`): "Generic rule `update_kv` actions cannot
  target framework-owned graph buckets."
- **ADR-031** (`:103`) and **ADR-040** (`:342`) name `update_kv` as an existing action; **ADR-054** (`:221`) and
  **ADR-055** (`:698`) name `lifecycle_transition` in memory notes; **ADR-097** (`:31`) names `PredicateReconciler`
  for the agentic lesson curator: none binds the carried code.

## 9. Open issues against `processor/rule` and `graph/kvcatalog`

Queries: `gh issue list --state open --search "<q>" --limit 200` for `rule`, `kvcatalog`, `projection`, `lifecycle`,
`update_kv`, `reconcile`, `reconcile_predicates`, `bucket`, `framework-owned`, `IsFrameworkOwnedBucket`,
`FrameworkOwnedWriteRefusal`, `kv_writer`, `KVWriter`, `projection_contract`, `SetPredicateReconciler`,
`ProjectionBinder`, `lifecycle_transition`, `AssertRuleWritable`, `rule_pack`, `pack_id`, `MutationClient`. Kept:

- #294 (the guard pair; retires here).
- #25 (one handler per type; retires at PR 7). #350 (value constraints; ruled "the projection client only, for now").
- #787-#791 (rule-core PRs 8-12, filed for the alpha.9 order; #787 carries
  "`Register` and its inputs (families, lifecycle manager)").
- #141 (adoption: `UpdateWithRetryRead` for compare-and-set loops; ADR-110 Decision 2 binds framework-owned buckets).
- #196 (adoption: `internal/lifecycleguard`; no lifecycle owner here). #195 (adoption: `natsfixture.Open`).
- #704 (closed-loop control over rule-driven loops), #24 (durable execution epic), #9 (epic).

- Name the word, not the package: #703, #702, #714, #28, #756, #757, #778, #730, #712, #110, #109, #635, #108, #780,
  #779, #155, #554, #614, #84, #284, #134, #535, #734, #665, #776, #60, #484, #300, #775, #683, #765, #576, #111, #485,
  #630, #641, #477, #270, #81, #781, #647, #646, #602, #625.

## 10. Shape sweep (pin copy)

1. **A second spelling.**
   - F1: `actions_lifecycle.go:394-422` — `func buildJSONFieldIndex(t reflect.Type) map[string][]int {` beside
     `pkg/lifecycle/tags.go:325` and the manager's own field index.
   - F2: `projection_targets.go:66` — `func cloneProjectionContracts(contracts []projection.Contract)
     []projection.Contract {` beside main's `Contract.Clone`.
   - F3: the guard pair at three sites (§ 4).
   - F4: selector checks twice (`projection_derivation.go:104-118`, `projection_targets.go:84-95`).
   - F5: `actions_lifecycle.go:214` — `if leftovers := unresolvedTemplateVarRe.FindAllString(resolved, -1);
     len(leftovers) > 0 {` beside main's one scan.
   - F6: two nested-value fillers (`actions.go:2309-2339`, `actions_lifecycle.go:225-253`) with different reach.
2. **A copied shell:** none (no `Start`, `Stop`, `Health` or watch loop).
3. **A layered interface with one implementation:** F7: `kv_writer.go:18` — `type KVWriter interface {`, one
   implementer (`:30`), exported "for testability" (`:17`). `LifecycleManager` (one implementer) is kept by PR 3 D5;
   `projection.PredicateReconciler` by the owner (#9 comment 6296023694, ledger `pkg/projection`).
4. **Exported surface with no reader:** F7 again (0 consumer readers). F8: `projectionTarget.Predicates`
   (`projection_targets.go:17`, filled `:131`), read by the tests only (`actions_reconcile_test.go:215`); the client
   takes the group's predicates from its own contract (`pkg/projection/mutation_client.go:192`).
5. **Classification by error text:** none (`grep -n 'err.Error()\|strings.Contains(.*Error'` over the carried files:
   0).

Also found: F9, `actions_lifecycle.go:83` passes `action.Reason` to `TransitionWith` as written, unfilled, while
  `lifecycle_fail` fills its reason (`:137`). F10, `kv_writer.go:99-105` creates any bucket it is named, History 5,
  and caches each store (`:41-46`, an unbounded map keyed by names that can come from a message, P2). F11,
  `actions.go:2299-2304`, with no writer: a logged success (P1). F12, `actions.go:1359-1366` `ttl` on a
  reconcile sets `ExpiresAt`, which nothing enforces (`message/triple_identity.go:31-33`; PR 4 D6). F13,
  `actions.go:1389-1400`, the request ID built from `effectiveID`, which main replaced with the load-time cap key
  (`load.go:45-48`); its reader is the projection client, which stamps `Metadata.RequestID` into each statement's
  `Context` (`pkg/projection/mutation_client.go:371-373`), stored and part of triple identity
  (`message/triple_identity.go:21`, `:69`). Disposition: kept, built from the cap key (PR 2 D8).

## 11. Same-class collision table (the action KV writer)

| Dimension | Evidence |
| --- | --- |
| Semantic class | write a JSON document into a product KV bucket named by a rule |
| Owners | `natsclient.KVStore` (`natsclient/kv.go:487` `UpdateJSON`, `:207` `Put`); `rule.StateTracker` (`RULE_STATE`, `processor/rule/state_tracker.go`); `config.Manager` (the config family, `config/manager.go:212`) |
| Catalogs | `graph/kvcatalog` (framework buckets, all owner-only); product buckets have no catalog by rule (`kvcatalog.go:19-23`) |
| Status | none: no status key for a product bucket (`git grep -n -i 'status' -- natsclient/kv.go`: retry status only) |
| Lifecycle | the pin creates on first write (P7); nothing deletes; no TTL set |
| Ownership | product-owned; the framework refuses its catalogued buckets only (ADR-110 D1, ADR-104). Not catalogued: the rule engine's own `RULE_STATE` (pin `processor.go:628-650`, a plain create at `:641`) and `RULE_SCHEDULES` (`:761-800`, `:789`), which arrive with PRs 7, 8 and 11; until they get owner-only rows a guard over the catalog admits them, a message-filled bucket name included |
| Readers | product code (none in semteams or semboids configs; pin `rule_integration_test.go:793` pre-creates `PLAN_STATES`) |
| Writers | the action only, through `KVStore.UpdateJSON` (merge, compare-and-set retry, `natsclient/kv.go:487-514`) or `Put` |
| Recovery | none; a failed write fails the action (ADR-111 Decision 3 for a commit that may have landed) |

## 12. Adopter seam inventory

Who carries it: semteams (8 `lifecycle_transition`, 6 `reconcile_predicates`, a declared envelope, two test fakes of
`LifecycleManager`) and semboids (1 `lifecycle_transition`), from PR 8 on; nothing a product runs changes in PR 5,
because no processor exists until PR 8.

1. What they must know: (a) a pack with lifecycle actions needs the lifecycle manager handed to the rule
   registration; (b) a reconcile whose subject is a template needs a declared `projection_contracts` envelope (as at
   the pin, P5); (c) whatever the guard and bucket rules become for `update_kv` (0 uses). semteams' main already calls
   `service.ConfigureRulePackMutations` (`cmd/semteams/main.go:235`), which hands the reconciler over.
2. If they do nothing: (a) at the pin, every lifecycle action fails at fire with a wiring message (P1), after its
   rule matched; (b) boot fails naming the unresolved target (P5); (c) at the pin, a missing writer is a logged
   success (P1), an unfilled token writes its own text (P2), and a typo creates a new bucket (P7).
3. Where they find out: the pin gives a runtime error at fire for (a), a boot error for (b), nowhere for (c).
4. What they should have to know: (a) one fact, found at boot; (b) one fact, found at boot; (c) nothing silent.

## 13. Intent check

No boundary moves: the three action families are admitted (split plan row 5; #8 Q15; target-shape § 2).

## 14. What PR 5 sends forward

- PR 7: fill `ec.Lifecycle` from the same manager the executor holds; `Fire`'s `now` for the reconcile and KV
  timestamps if it wants it.
- PR 8: derive the effective contracts once, build `NewHandlers` and `ProjectionBindings` from that one value; the
  manager at registration sets the lifecycle switch; the KV writer over the processor's client; `Config.Validate`
  and preflight need the handler set's settings; carries `config_projection_test.go`, `projection_bindings_test.go`
  and the moved derivation and reconcile tests.
- PRs 7, 8 and 11: give `RULE_STATE` and `RULE_SCHEDULES` owner-only catalog rows when they create them, so
  `update_kv` cannot overwrite the rule engine's own state (§ 11).
- PR 9: `rule_integration_test.go:773-930` (`update_kv` end to end).
- PR 10: the reconcile receipt's revision for the own-write skip (`actions.go:1424-1426`).
- PR 12: hot-reloaded rules checked against the boot-time contracts (`actions_reconcile_test.go:394-426`,
  `projection_derivation_test.go:357-411`).
