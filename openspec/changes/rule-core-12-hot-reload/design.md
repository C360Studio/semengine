# Design: rule-core-12-hot-reload

Split plan PR 12 (#791). Pin paths are SemStreams `8b99efe9`, `processor/rule/`; main paths are at base `0420a32d`.
Evidence: `inventory.md` (§ n, F n), the robfig probes P6-P9 (`notes/probe-robfig-reload.md`) and the boot-boundary
probes P10-P12 (`notes/probe-boot-boundary.md`). Round 2: the design judge's round-1 rulings (PR #827 comment
7323918934) settle Q1-Q4, and its replacement wording stands verbatim under D1-D2, D3-D4, D6 and D8.

## Goal and non-goals

A running rule processor takes a new rule set, expression and cron rules alike, without a restart (ADR-094 "Rule
definitions are the one live exception"). A product changes the set either directly on the processor (semboids) or
through rules stored under `rules.<id>` in the configuration bucket (semteams).

Non-goals: changing the component envelope live (ports, the entity watch, graph integration, pack ID, projection
bindings; ADR-094 `:90-92`); ADR-094's receipts, per-revision outcomes and activation bucket (D7, Q4); the agent tools
that call the CRUD methods (semteams owns them now that agentic tools are not ported).

## Rulings (judge, round 1)

- **Q1.** Work already admitted finishes with its starting rules. Records are kept by rule ID through edit, removal and
  re-add, cron's schedule record included; an edited action with a different cap key starts a fresh count. Reload
  performs no state I/O, fires no exits and replays no entities; entity deletion, recovery and bootstrap keep their
  semantics.
- **Q2.** The boot file and inline definitions are the baseline. Stored definitions overlay them by ID, stored-only IDs
  are appended in order, and nothing is written at boot. Deleting an override exposes the baseline; deleting a
  stored-only rule removes it.
- **Q3.** An invalid initial candidate fails boot naming the member and cause, before bootstrap actions or the cron
  missed-tick report. An invalid live candidate leaves the whole last accepted set active; a later change retries the
  current desired set, any still-invalid member included. A decode failure is a refusal too.
- **Q4.** The direct apply result, the manager's outcome log and the per-pack applied/refused metric, as an explicit
  departure from #791, split.md's "activation facts" and ADR-094's per-revision contract (inventory § 1).

## Decisions

**D1-D2. Two typed methods and a single switch.**

```go
func (p *Processor) Rules() []Definition
func (p *Processor) ApplyRules(defs []Definition) error
```

Rules returns a caller-owned copy of the ordered definitions. Changing a returned definition or a previously submitted
definition, including a nested action body, cannot change live behaviour. Construction and apply share Load, feed
validation and the existing duplicate-ID check. If duplicate diagnostics name both sources, extend the existing
diagnostic. On apply, check projection obligations against the bindings fixed at boot. Removing their last use does not
require unbinding them. Refuse an uncovered obligation or an enabled expression rule with no matching input. Publish a
complete accepted set once. A refusal leaves rules, timer entries and status intact. Capture the selected rules once per
admitted delivery. Use the existing keyed execution paths without an owner lane. Support apply before Start and while
running. Once shutdown has closed admission, refuse a new apply.

The duplicate-ID check is `refuseRepeatedRuleIDs` (`projection_contracts.go:76-81`, `:114-127`), already on the
construction path (`processor.go:153`); this change adds no second guard. No `map[string]any` methods and no
`HotReloadTarget` (F8, F13). Ruling item 4: an edit halfway through a delivery must not run actions from two sets; the
entity job already carries its selected rules (`entity_input.go:158`, `:248`), and a message's evaluation and a tick
take theirs once. Proofs: `TestApplyRules` (generated, against a reference model), `TestApplyRulesCopies`,
`TestApplyDuringEvaluation`, `TestApplyBeforeStart`, `TestApplyAfterStopRefused`.

**D3-D4. Keep robfig and the existing record ownership.**

The first enabled cron rule applied to a running pack starts ticking even if the pack started with none. Use the
existing robfig timer and keyed pool. A tick admitted before the switch finishes under its starting rule. After the
switch an obsolete callback cannot admit work or recreate a removed next-tick series. While a tick for an ID is queued
or running, another tick for that ID is skipped, including across an edit or remove/re-add. Preserve an unchanged
schedule. A successful Stop joins admitted work and leaves no timer or next-tick series. Prove the first hot-added cron
rule and replacement while an old tick is held, using the normal admission path.

P6-P9 qualify live entry changes and robfig's callback join (`Stop` waits for a removed entry's running job); the
admission, overlap and series behaviour above is the processor's own, proved by `TestApplyFirstCronRule` and
`TestApplyCronReplaceWhileHeld` (inside `testing/synctest`). Records follow Q1: an apply reads, writes and deletes no
`RULE_STATE` record (`TestReloadKeepsRecords`, `TestHotAddedEntityRule`).

**D5. Status and metrics (Q4).** Reuse the injected registry, live status and the active-rules gauge.
`semengine_rule_reloads_total{pack_id,outcome}`, `outcome` `applied` or `refused`, counts each attempted activation
exactly once: a direct `ApplyRules`, and each candidate the manager builds, including one refused before the processor
apply (a stored member that does not decode). A store acknowledgement, CRUD validation and the delivery of a watch
entry are not activations. No receipt type, history reader or bucket. Proof: `TestReloadMetrics`.

**D6. The config manager.**

Register the rules family before config starts. Establish one complete initial desired set and an ordered handoff to
live changes before releasing rule-processor startup. Use the existing family watch’s delivered values and deletions.
Make initial completion observable to its consumer, including for an empty family. Qualify the boot boundary at the
pinned versions with a concurrent overwrite and delete, so stale initial data cannot replace a newer update and an
omitted or invalid initial member cannot silently permit bootstrap. If completeness cannot be established, Start fails
under its caller’s context. Keep the latest desired bytes per member, including invalid bytes until corrected or
deleted. The handler only records the change and signals the manager’s worker. The worker validates and applies a whole
candidate. No per-change Get, retry timer, debounce or live re-list is needed. Desired reads return the file overlay
with stored changes, or a named error when it cannot be decoded. Rules reports the last accepted set. Keep the lifecycle
guard and ADR-113’s Start-bounded initialization, Stop-owned run lifetime and retryable join.

SaveRule validates the submitted definition with the processor’s loader and handler set before persisting it. DeleteRule
removes the named override. Validate the whole effective set at activation. A stale local precheck of the entire store
cannot promise what a concurrent writer will leave there, and must not prevent correcting one of two invalid stored
members. A deployment opting into stored rules binds exactly one selected pack before StartAll and refuses ambiguous
selection. The direct-only processor needs no config manager.

How initial completion is made observable (P10-P12). The watch's end-of-snapshot marker alone is not enough: in 23 of
2,000 runs it came before a member being overwritten (P10). Right after opening each family watch, `config.Manager`
reads the family's last stream sequence; a failed read fails its `Start`. A family's initial set is complete once the
marker has come and an entry at or past that sequence has been delivered, or at the marker when the family has no
message (P11; a trailing delete counts, P12). Entries until then are delivered with `Initial` true; then the handler
gets one entry with the new operation `KeyFamilySynced`. In P10 this rule left nothing out and delivery order never
put an older value after a newer one. A lost watch never syncs, so the rule manager's `Start` fails under its context.

```go
func NewConfigManager(logger *slog.Logger) (*ConfigManager, error)
func (m *ConfigManager) KeyFamily() *config.KeyFamily
func (m *ConfigManager) Start(ctx context.Context, processors []*Processor) error // exactly one, else refused naming the packs
func (m *ConfigManager) Stop(ctx context.Context) error
func (m *ConfigManager) SaveRule(ctx context.Context, id string, def Definition) error // refuses id != def.ID
func (m *ConfigManager) DeleteRule(ctx context.Context, id string) error
func (m *ConfigManager) GetRule(ctx context.Context, id string) (*Definition, error)
func (m *ConfigManager) ListRules(ctx context.Context) (map[string]Definition, error)
```

`Start` waits for the sync under its context, then builds, counts and applies the initial candidate; a refusal fails
`Start` naming the member and cause (Q3). Its worker then runs on a context only `Stop` ends.
`// shortcut: one hot-reloading pack per deployment (the "rules" prefix); key by pack when a product runs two.` Proofs:
`TestKeyFamilySyncsUnderConcurrentWrites`, `TestKeyFamilySyncsEmptyFamily`, `TestConfigManagerAppliesStoredRules`,
`TestConfigManagerRefusedInitialSet`, `TestConfigManagerLiveChange`, `TestConfigManagerInvalidMemberRetried`,
`TestSaveRuleChecksTheDefinition`, `TestConfigManagerRefusesAmbiguousSelection`, `TestConfigManagerLifecycleSuite`.

**D7. Activation facts (Q4).** Not built: D5's counter and the manager's outcome log, plus `ApplyRules`' return to a
direct caller. A CRUD success acknowledges storage only; a log or an aggregate counter cannot establish the outcome of
a particular revision.

**D8. Consumer migrations.**

semboids changes its required RuleControl binding and pair toggle to Rules and ApplyRules. semteams keeps its family
registration and changes its target discovery and boot ordering so the selected processor has accepted the stored
overlay before its own Start. Preserve stop-before-processor teardown, including cleanup if subsequent boot fails.
Preserve GetRule’s pointer and ListRules’ ID-keyed result. Keep SaveRule(ctx, id, def) and reject a disagreement between
id and def.ID, so this port introduces no extra tool-interface migration for its own sake. At cutover, semteams’ tool
output describes saved, deleted or desired rules accurately. Qualification remains a consumer check.

**D9. Docs, ADR, ledger.** `processor/rule/docs/examples.md` (split.md: PR 12), the hot-reload sections of
`configuration.md` and `operations.md`, `docs/boot.md` (the config manager between steps 8 and 10, stopped before
`StopAll`), the `config` docs for `KeyFamilySynced`. ADR-094's header distinguishes whole-set hot activation (ported)
from the omitted receipt, per-revision outcomes, activation bucket and dependent status reads, and keeps ADR-113's
lifecycle override. The consumer migrations are described as pending until qualified. The ledger records the
adaptations and drops (F1-F13) on the `processor/rule` and `config` rows.

## Generated checks

`TestApplyRules` runs a seeded sequence of random sets (add, edit, disable, remove, retype, refused) against a
reference model of the expected live set and cron entries; seed, completed checks and a replayable failure are
recorded (`docs/testing.md`). `TestKeyFamilySyncsUnderConcurrentWrites` repeats P10's concurrent overwrite and delete
and checks every synced set against the bucket's state at the sync. The other proofs are examples, each fixing one
ordering by holding work on a channel.

## Risks

- P10 measured one server image and one client version; a bump to either reruns it (`notes/probe-boot-boundary.md`).
- A stored rule that boots fine and later meets a changed handler set fails the next boot (Q3), as a bad file rule does.
- Merge order: after PR 11 (merged). Merge `origin/main` before the final review; #761 (nats.go 1.56.0) reruns P10.
