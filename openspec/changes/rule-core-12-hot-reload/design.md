# Design: rule-core-12-hot-reload

Split plan PR 12 (#791). Pin paths are SemStreams `8b99efe9`, `processor/rule/`; main paths are at base `0420a32d`.
Evidence: `inventory.md` (§ n, F n) and the robfig probes P6-P9 (`notes/probe-robfig-reload.md`). Owner questions
Q1-Q4 are in `proposal.md`; each decision below that rests on one names it.

## Goal and non-goals

A running rule processor takes a new rule set, expression and cron rules alike, without a restart (ADR-094 "Rule
definitions are the one live exception"). A product changes the set either directly on the processor (semboids) or
through rules stored in the configuration bucket under `rules.<id>` (semteams).

Non-goals: changing the component envelope live (ports, the entity watch, graph integration, pack ID, projection
contracts; ADR-094 `:90-92`); more than one hot-reloading pack per deployment (D6); ADR-094's activation-fact bucket
(D7, Q4); the agent tools that call the CRUD methods (semteams owns them now that agentic tools are not ported).

## Decisions

**D1. The processor's surface: `Rules` and `ApplyRules`.**

```go
func (p *Processor) Rules() []Definition           // the live set, in order, as decoded
func (p *Processor) ApplyRules(defs []Definition) error // check the whole set, then switch to it, or change nothing
```

No `map[string]any` (F8), no `GetRuntimeConfig`/`ValidateConfigUpdate`/`ApplyConfigUpdate` (F7, F9), no
`HotReloadTarget` (F13): `ApplyRules` refuses atomically, so a separate validate call adds nothing. semboids' toggle
becomes "read `Rules()`, flip `Enabled` on the pair, `ApplyRules`". The config manager calls the same unexported path
with per-rule sources. Proof: `TestApplyRules`.

**D2. One check, one switch (ADR-094 `:94-95`; F1).** `ApplyRules` loads every definition with the handler set built at
construction and runs construction's feed checks, so it refuses, naming the rule and its source:

- a rule `Load` refuses;
- an ID used twice (construction gains this refusal too, inventory § 3);
- an enabled entity rule when the processor has no entity input, and an enabled message rule when it has no message
  input (PR 10's forward);
- a set whose projection contracts, worked out as at construction, differ from the ones the reconciler was bound to.

Construction's refusal of an entity input with no patterned rule stays at construction only: the watch is fixed at
boot and feeding no rule is harmless. On any refusal nothing changes. Otherwise the processor switches to one new
immutable rule set (the four lists and the status counts) in one step. A definition equal to the live one keeps its
loaded rule, so its once-only warnings and its cron entry carry on. Applies are serialized with each other and with
`Start`'s timer build. An apply does no I/O and waits on nothing but the timer's own loop (P6-P9), so it takes no
context.

Ruling item 4, the owner lane: not carried. Each message, entity update and tick takes the current set once, when it
is accepted (a message when its evaluation begins, an entity update when its job is queued, a tick when its entry
fires), and keeps it to the end. That replaces the lane's job of ordering runtime changes against evaluations, with
nothing queued. Proof: `TestApplyDuringEvaluation` (a held evaluation finishes under the old rule; the next delivery
uses the new one).

**D3. Cron entries follow the set (PR 11's forward; P6-P9).** On a switch while the timer runs, a cron rule that was
removed, disabled or changed loses its entry, and one that was added, enabled or changed gets one; an unchanged rule
keeps its entry and its overlap flag. A removed entry's running tick finishes, and `Stop` still waits for it (P7).
Next-tick series are set and deleted with the entries. Before `Start`, a switch only changes the set `Start` builds the
timer from; after `Stop`, there is no timer to change. The startup missed-tick report covers the cron rules in the set
at `Start`. Proof: `TestApplyCronRules` (inside `testing/synctest`).

**D4. Work in flight and saved state (Q1).** Work already accepted finishes under the rule set it was accepted with
(D2), queued entity jobs included. Saved
records in `RULE_STATE` are kept by rule ID through every edit, removal and re-add: match state, cooldown and every-N
counts carry over, an action whose cap key changed starts a new count (PR 7's forward), and a removed rule's records,
its cron record included, stay and are picked up if the rule returns. Removing a rule therefore acts like disabling
it, and needs no I/O. A disabled rule is given to no input, so it never runs `on_exit` against saved matches. A rule
added or enabled while running sees an entity from that entity's next change; the next restart's bootstrap evaluates it
over every entity. Proof: `TestReloadKeepsRecords`, `TestHotAddedEntityRule`.

**D5. Status and metrics follow the set.** `DebugStatus` and `semengine_rule_active_rules{pack_id}` report the live set.
New: `semengine_rule_reloads_total{pack_id,outcome}`, `outcome` `applied` or `refused`, counted by `ApplyRules`.
Proof: `TestReloadMetrics`.

**D6. The config manager (semteams' seam).**

```go
func NewConfigManager(logger *slog.Logger) (*ConfigManager, error)
func (m *ConfigManager) KeyFamily() *config.KeyFamily // register with config.WithKeyFamily before config.Manager.Start
func (m *ConfigManager) Start(ctx context.Context, p *Processor) error
func (m *ConfigManager) Stop(ctx context.Context) error
func (m *ConfigManager) SaveRule(ctx context.Context, def Definition) error
func (m *ConfigManager) DeleteRule(ctx context.Context, id string) error
func (m *ConfigManager) GetRule(ctx context.Context, id string) (Definition, error)
func (m *ConfigManager) ListRules(ctx context.Context) ([]Definition, error)
```

- **Where it starts.** The root calls `Start` after `ConfigureFromServices` and before `StartAll` (`docs/boot.md` steps
  8 and 10), with the one processor `service.ComponentsImplementing[*rule.Processor]` returns, and `Stop` before
  `StopAll`. Stored rules are then part of the set the processor starts with, so the entity bootstrap and the
  missed-tick report cover them as they cover file rules.
- **What it applies (Q2).** The processor's file and inline rules, each replaced by a stored rule with its ID, then the
  stored rules with new IDs in ID order. Nothing is written at startup (F5): a changed rules file takes effect at the
  next boot, deleting a stored rule brings back the file's version, and a file rule is switched off live by storing it
  with `enabled: false`.
- **`Start`.** Refuses a nil context and a nil processor, and runs once (`internal/lifecycleguard`, F3). Under `ctx`
  it lists the family once, decodes each entry with `DecodeDefinition` (source `rules.<id>`), refuses an entry whose
  rule ID is not its member name, and applies the set. A read error or a refused set fails `Start`, naming the rule
  and cause (Q3). It then starts its loop on a run context that only `Stop` ends (ADR-113, F2).
- **The loop.** The family's handler records the changed member name and leaves a one-slot wake-up; it never blocks.
  The loop reads each pending name with `Get` (absent means deleted), updates its stored-rule map and applies the
  overlaid set. It never lists the family again, so #821 cannot drop a live rule (F6); a name left out of `Start`'s
  one listing because it was being overwritten arrives through the watch. A refused set is logged at Error naming the
  rule and counted `refused` (D5); the live set stays, and the next change tries again (Q3). A failed read keeps the
  name pending, is logged, and is read again after one second or at the next change. No debounce (F11).
- **`Stop`.** Ends the run context and joins the loop; ctx bounds the wait, and a later `Stop` waits again.
- **CRUD.** `SaveRule` and `DeleteRule` refuse before `Start`, check the resulting set with the processor's check (D2)
  without applying it, and write; the switch then follows through the watch, so success means stored, not yet live
  (ADR-094 `:103-104`). `GetRule` and `ListRules` read the stored rules over the processor's file rules; `ListRules`
  lists the family, so it can miss a rule being overwritten at that moment (#821, a read only).
- **One pack.** `Start` takes one processor. `// shortcut: one hot-reloading pack per deployment (the "rules" prefix);
  key by pack when a product runs two.` Both consumers run one (inventory § 4).
- Proofs: `TestConfigManagerAppliesStoredRules`, `TestConfigManagerLiveChange`, `TestConfigManagerRefusedSet`,
  `TestConfigManagerReadRetry`, `TestSaveRuleRefusesWhatApplyWould`, the lifecycle suite on the config manager.

**D7. Activation facts (Q4).** Not built. `ApplyRules` returns its outcome to a direct caller; the config manager's
outcome is a log line and the `refused`/`applied` counter (D5), and `Rules()` shows what is live. ADR-094's per-revision
outcomes, receipts and activation bucket (`:98-121`) were never built at the pin (inventory § 1); its header records
this as a decision not ported, for the owner.

**D8. Consumers migrate.** semboids binds `Rules` and `ApplyRules` instead of its three-method interface. semteams
calls `Start(ctx, processor)` before `StartAll` instead of its `rule-config` service's start after it, and
`SaveRule(ctx, def)` instead of `SaveRule(ctx, id, def)`. The split plan's "semteams qualifies after 12" holds.

**D9. Docs, ADR, ledger.** `processor/rule/docs/examples.md` (split.md: PR 12), the hot-reload section of
`configuration.md` and `operations.md`, `docs/boot.md` (the step-9 call), ADR-094's header (rule activation ported,
D7's decision named), and the `processor/rule` ledger row (carried; F7-F13 dropped).

## Generated checks

`TestApplyRules` runs a seeded sequence of random sets (add, edit, disable, remove, retype, refused) against a
reference model of the expected live set and cron entries; seed, completed checks and a replayable failure are
recorded (docs/testing.md). The other proofs are examples: each fixes one ordering by holding work on a channel.

## Risks

- An apply racing `Start`'s timer build: serialized (D2); `TestApplyDuringStart`.
- A stored rule that boots fine and later meets a changed handler set fails the next boot (Q3): that is how a bad file
  rule fails today.
- Merge order: after PR 11 (merged). Merge `origin/main` before the final review; #761 would only move the F5 citation.
