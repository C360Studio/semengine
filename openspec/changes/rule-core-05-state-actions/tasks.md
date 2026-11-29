# Tasks: rule-core-05-state-actions

Gates per code task: `task verify` on a clean tree. Pin paths are SemStreams `8b99efe9`, `processor/rule/`. Each unit
(A, B, C: task groups 2, 3, 4) ends at a local clean-tree `task verify` pass and is a stop for review.

## 1. Design

- [x] 1.1 The inventory review passes, the design review passes; the owner fills `Approved-by:`. Judged instead under
  hold-my-beer: codex (gpt-6.2-astra, high) at sha256:974186071542, PR #796 comment 7257825467, recorded in 6ce6b276.
- [x] 1.2 A cross-provider judge answers, before any code, "Are one error-returning framework-bucket check, a KV write
  that only opens existing buckets, a reconcile that re-sends its first request (request ID from the cap key) on a
  revision conflict up to five attempts, and a lifecycle manager handed to the executor once with a handler-set switch
  that refuses lifecycle actions at load, the right shape for framework-owned buckets and lifecycle state?" (`design.md`
  D2-D5), recording `Judged-by:` on PR #796 (owner ruling, #9 comment 7256403168), or the owner declines that read. Ruled
  yes at 31ff92bc by codex (gpt-6.2-astra, high), PR #796 comment 7257755453; its D4 and request-ID wording folded in.
- [x] 1.3 Start implementation once 1.1 and 1.2 are done; merge `origin/main` into this branch first if it moved.

## 2. Unit A: the guard and `update_kv`

- [ ] 2.1 Tests first, each seen to fail first; after 2.4 run `task mutate:check` on the guard's three call sites and the
  key check, and record detected or survived in `notes/2.1.md`, with why examples suffice outside the derivation
  (`design.md` D7).
  - `TestCheckGenericWrite` (D2), in `graph/kvcatalog`: each catalog bucket named by its literal string (not read from
    the table), and `semengine_config_acme_dep`, are refused, classified invalid, naming the owner and the remedy; the
    bare prefix `semengine_config` and `APP_PLAN_STATES` return nil. The existing `IsFrameworkOwnedBucket` assertions
    (`kvcatalog_test.go:90`, `:165-236`, `kvcatalog_storage_report_test.go:33`, `owned_bucket_retention_test.go:9-36`,
    `owned_bucket_retention_integration_test.go:145`) move onto it.
  - `TestBuiltinCheck` gains: `update_kv` with a literal framework bucket, an empty `bucket`, an empty `key` refused at
    load naming the cause; a templated bucket accepted (pin `config_validation.go:382`,
    `entity_suffix_index_ownership_test.go`, `operational_bucket_ownership_test.go`,
    `shared_config_bucket_ownership_test.go`, rewritten as one table).
  - `TestUpdateKVRun` (D3), over a stand-in writer: merge and overwrite (pin `actions_test.go:2875-2934`); nested
    payload filling (`:2935-2982`, `:3066-3128`); a bucket filling to `ENTITY_STATES` refused with nothing written
    (`:3002`); an unfilled token in bucket, key and a nested payload string each fails naming field and token, nothing
    written; a filled key `a b*>` refused by `ValidateKVLiteralKey`, nothing written.
  - `TestKVWriter` (D2, D3), integration on the package's shared NATS server (`natsfixture.Open`): a put to an absent
    bucket fails and `GetKeyValueBucket` still finds none; put then merge on an existing product bucket keep the merged
    keys; `ENTITY_STATES` and a config-family member are refused before any bucket is opened or created.
- [x] 2.2 `kvcatalog.CheckGenericWrite(bucket string) error` with the wording of `FrameworkOwnedWriteRefusal`;
  `IsFrameworkOwnedBucket` and `FrameworkOwnedWriteRefusal` removed; `graph/constants.go:64` and the package comment
  (`kvcatalog.go:10-12`, `:26`) and `graph/README.md:195` updated; an amendment line under ADR-110's Status names the
  check (D2, D6). Check: `git grep -n 'IsFrameworkOwnedBucket\|FrameworkOwnedWriteRefusal' -- '*.go' '*.md'
  ':!docs/adr/*' ':!openspec/changes/archive/*'`: 0.
- [x] 2.3 The KV writer from `kv_writer.go` (D3): unexported, over `*natsclient.Client`, must-exist through
  `GetKeyValueBucket`, `CheckGenericWrite` before every open, a concurrency-safe handle per opened bucket, no logger,
  no cache constructor; put through `KVStore.Put`, merge through `KVStore.UpdateJSON`.
- [x] 2.4 The executor takes the KV writer, required, refused when absent (`TestNewActionExecutorRefuses` gains the
  case); `update_kv`'s `Check` and `Run` from `actions.go:2250-2339` and `config_validation.go:382-386` (D2, D3), `Run`
  calling `CheckGenericWrite` after filling and before the writer; every caller of `newActionExecutor`
  (`git grep -n 'newActionExecutor('`: 6) updated.

## 3. Unit B: projection contracts and `reconcile_predicates`

- [ ] 3.1 Tests first, each seen to fail first; after 3.4 run `task mutate:check` on the target check, the retry bound
  and the contracts-and-reconciler agreement, recorded in `notes/2.1.md`.
  - `TestProjectionContracts` (D4): the pin's derivation tests (`projection_derivation_test.go:15-299`, `:440-486`),
    definitions built by decoding JSON; with several refusing actions, the one named is the least by rule ID, list,
    position; plus the generated check: shuffled rule order gives equal contracts or the same refusal naming the same
    action, seed and completed checks recorded, the assertion shown to run.
  - `TestReconcileCheck` (D4): the pin's target table (`actions_reconcile_test.go:125-216`) through `Load` with a set
    built from the test contracts; with no contracts every reconcile action is refused; `ttl` refused naming the key;
    the index keeps its own copy (`:218-232`).
  - `TestReconcileRun` (D4), over a stand-in reconciler: the request's contract, group, entity, one statement under
    `rule_engine` and request ID `rule:<rule>:<entity>:<iteration>:<cap key>` (`:234-264`); a raw empty object sends no
    statement; a token filling to "" still sends one (`:266-285`); typed whole tokens (`:287-304`); an unfilled token
    fails with no request; a `*projection.MutationError` reaches the caller through `errors.As` (`:306-349`, less the
    revision record); a revision conflict then success sends two equal requests, request ID included; five conflicts
    fail after exactly five, the desired value the first fill's (`:351-392` rewritten); a commit-unknown fails after
    exactly one.
  - `TestNewActionExecutorRefuses` gains: contracts with no reconciler; a reconciler with no contracts.
  - `TestReconcileAction` (D4), integration, a real projection client and graph-ingest on the shared server: replace
    writes the rule statement and leaves another source's statement of the predicate; a clear removes the rule
    statements of every predicate in the group and nothing else.
- [ ] 3.2 `projectionContracts` from `projection_derivation.go` and the target index from `projection_targets.go` (D4),
  copying through `Contract.Clone`, one reconcile decode shared with `Check` and `Run`, every refusal collected and the
  least by rule ID, list, position reported, no `Predicates` on the resolved target.
- [ ] 3.3 An unexported build of the handler set with the pack's contracts, for PR 8's processor: it validates them
  (`projection.ValidateContracts`), keeps its own copy and builds the index; `NewHandlers` builds a set with none;
  reconcile `Check` resolves its target; `ttl` leaves `builtinBodyKeys` (`builtin.go:29`); every `NewHandlers` caller
  (`git grep -n 'NewHandlers('`: 17) compiles unchanged or is updated.
- [ ] 3.4 The executor takes the reconciler, and `run` the loaded action's cap key; the outputs' private reconcile
  re-sends one request up to `replaceAttempts` (`triple_writer.go:23`); reconcile `Run` from `actions.go:1313-1435`
  with its request ID from the cap key (D4). Not carried: `ttl`, the revision record, the Debug lines.

## 4. Unit C: lifecycle actions

- [ ] 4.1 Tests first, each seen to fail first; after 4.3 run `task mutate:check` on the switch refusal and the `set`
  check, recorded in `notes/2.1.md`.
  - `TestLifecycleActions` (D5): the pin's 19 tests (`actions_lifecycle_test.go:237-723`) rewritten over one fake
    manager (main's `fakeLifecycleManager` gains the four methods; the pin's `Get`, `Create`, `Transition` are not
    carried); the transition's reason filled; an unfilled workflow, phase, reason, `set` string value or typed entry's
    string `value` fails naming field and token, the manager not called.
  - `TestBuiltinCheck` gains: each `lifecycle_*` type refused with `LifecycleActions` off, saying the rule processor has
    no lifecycle manager, and accepted with it on; a `lifecycle_complete` action carrying `reason` refused naming it.
  - `TestNewActionExecutorRefuses` gains: the switch on with no manager; a manager with it off.
  - `TestLifecycleTransitionAction` (D5), integration, a real manager and graph-ingest on the shared server: a
    transition with a `set` field moves the phase and writes the field in one revision; a `set` on a
    non-writable field changes nothing.
- [ ] 4.2 `LifecycleManager` gains `TransitionWith`, `Complete`, `Fail`, `AssertRuleWritable` (PR 3 D5); its doc says
  what each caller uses; `var _ LifecycleManager = (*lifecycle.Manager)(nil)` stays.
- [ ] 4.3 `HandlerConfig.LifecycleActions`; the executor takes the manager; the three handlers from
  `actions_lifecycle.go` (D5), filling with the one scan; the pin's regex, `requireLifecycleManager` and Debug lines not
  carried.

## 5. Ledger, docs, PR body

- [ ] 5.1 Carry the tests of inventory § 1's Carried column rewritten to the harness rules (`t.Context()`, actions
  built by decoding JSON, the executor through its one constructor). Check: `go doc ./processor/rule` lists no name
  without a reader outside the package or a spec line.
- [ ] 5.2 Ledger: the `processor/rule` row adds what this PR carries and does not (inventory § 1), with #294's item;
  the `graph` row's `graph/kvcatalog` item (`docs/admission-ledger.yaml:2128`, `:2164`) names `CheckGenericWrite` in
  place of the pair; the `processor/rule/docs/
  actions.md` row drops "Not carried: update_kv (PR 5)"; the `pkg/lifecycle` row's `consumer_purpose` adds the rule
  actions. Keep the `scripts/cover-check.sh` floors (`:33`, `:78`). Check: `task ledger:check`, `task cover:check`.
- [ ] 5.3 Docs: `processor/rule/docs/actions.md` gains `update_kv`, `reconcile_predicates` (with the pack's contracts)
  and the lifecycle sections, checked against the code; `syntax.md`'s key table (`:211`) loses `ttl`; `doc.go`'s
  Actions section; the `processor/rule/` row of `docs/repository-map.md`. Check: `task docs:check`.
- [ ] 5.4 The PR body states the carried pin lines, production and test, as `sed -n a,bp | wc -l` ranges, and its
  adopter section says: from PR 8 a product hands its lifecycle manager to the rule registration or its lifecycle
  rules are refused at boot; a reconcile with a templated subject needs a declared envelope; a reconcile retries a
  conflict, five attempts in all; a KV write needs an existing bucket and a valid key; `LifecycleManager` has six methods.

## 6. Land

- [ ] 6.1 Sync `openspec/specs/rule-actions/` and `rule-definitions/` and archive the change as the PR's last content
  commit. Check: `task spec:check`.
