# Inventory: rule-core-12-hot-reload

Split plan PR 12 (#791). Pin: SemStreams `8b99efe9`, paths under `processor/rule/` unless named, read on a clean copy
(`git archive 8b99efe9 processor/rule`). Main: base `0420a32d`, paths under `processor/rule/` unless named.
Consumers: semteams `c8571b34`, semboids `37dbdb0` (read-only).

## 1. What the pin carries (inventory row 12)

| File | Lines | What it is |
| --- | --- | --- |
| `kv_config_integration.go` | 381 | `ConfigManager` (`:52-69`), `HotReloadTarget` (`:31-35`); seed `:283-302`; debounced loop `:197-223`; full-replace reconcile `:230-272`; CRUD `:312-381` |
| `runtime_config.go` | 360 | `ApplyConfigUpdate` (`:18-46`), the per-rule apply `:105-158`, cron register and schedule-record delete `:175-222`, `:310-323`, `GetRuntimeConfig` `:326-346` |
| `config_validation.go:17-75` (part) | ~60 | `ValidateConfigUpdate` |
| `processor.go:563-591` (part) | ~30 | `LoadedRuleDefinitions`, `submitRuntimeCommand` (the owner lane's submitter) |
| tests, six files | 1,467 | `kv_config_*_test.go`, `kv_hot_reload_integration_test.go`, `runtime_config*_test.go` |

**Activation facts are not at the pin.** `git grep -n -i "canceled_shutdown\|activation_status\|RULE_ACTIVATION"
8b99efe9 -- '*.go'` finds nothing in the rule engine; the reconcile only logs (`kv_config_integration.go:144`, `:219`,
`:269`). ADR-094's "Desired rules and activation truth use KV Watch" (`docs/adr/094-…md:98-121`) was never built.
The split plan's "activation facts" names that section, not code.

## 2. Shape sweep (findings; disposition basis in brackets)

| # | Finding | Disposition |
| --- | --- | --- |
| F1 | The apply is not atomic: `applyRuleChangesContext` changes rule by rule and returns on the first error (`runtime_config.go:130-145`), leaving half the new set live | required [ADR-094 "rejected candidate leaves the previous generation unchanged", `094-…md:94-96`] |
| F2 | The loop's run context descends from `Start`'s (`kv_config_integration.go:132`): ending that context stops hot reload | required [ADR-113] |
| F3 | Lifecycle state is hand-rolled (`:61-65`, `:117-194`) | required [split.md PR 12: `internal/lifecycleguard`] |
| F4 | Every target gets every `rules.*` entry (`:256-264`) and seeding puts every pack's rules in one family (`:284-301`): with two packs, each runs the other's rules | required [ADR-094 "a rule write targets one boot-composed `pack_id`", `:103`]: one selected pack, ambiguous selection refused (D6) |
| F5 | Seeding with `Create` (`:291`): after the first boot a changed rules file is ignored, as the stored copy wins; a rule deleted in KV comes back at the next boot, because `Create` succeeds over a delete marker (nats.go v1.55.0 `jetstream/kv.go:1078-1080`) | dropped [Q2 ruling: files are the baseline, nothing written at boot] |
| F6 | The reconcile lists the family (`:231`, `ListRules` `:360` via `KeyFamily.Names`): a key overwritten during the listing can be left out (#821), and a full replace then removes that live rule until the next change | required [fail closed; #821 open] |
| F7 | `ApplyConfigUpdate` changes `enable_graph_integration` and watch buckets live (`runtime_config.go:72-95`) | dropped [ADR-094 fixes the envelope: integration mode, watch buckets, `:90-92`; PR 10 dropped `UpdateWatchBuckets`] |
| F8 | `map[string]any` in and out, round-tripped through JSON (`kv_config_integration.go:236-252`, `runtime_config.go:183`, `rule_loader.go:39`) | dropped [target shape §1: `DecodeDefinition` is the one decode; the map round trip is not carried] |
| F9 | `GetRuntimeConfig` reports `buffer_window_size`, `alert_cooldown_period`, `is_running` (`runtime_config.go:336-345`) | dropped [PR 8 dropped the keys] |
| F10 | `ReconcileCount` is exported "for tests only" (`kv_config_integration.go:274-278`) | dropped [no back doors] |
| F11 | The 250 ms debounce (`:23`, `:214`): the one-slot wake channel (`:56-59`) already folds a burst into at most one more pass | dropped [ponytail; no requirement] |
| F12 | Removing or retyping a cron rule deletes its schedule record (`runtime_config.go:292`, `:310-323`); other rules' records are kept | dropped [Q1 ruling: records kept by rule ID, cron's included] |
| F13 | `HotReloadTarget` has one implementer, `*Processor`, in the same package (`processor.go:589`) | dropped [one implementer; consumers name `*rule.Processor`] |

## 3. Main today

- The rule set is fixed at construction: `rules`, `messageRules`, `entityRules`, `cronRules` (`processor.go:60-73`),
  read without a lock by the message path (`message_path.go:105`, `:113`), the entity input (`processor.go:299-307`
  via `entity_input.go:158`, `:248`) and the timer (`processor.go:446`, `cron.go:58-66`). A tick keeps its entry's
  rule (`cron.go:47`, `:63`).
- `DebugStatus` and `active_rules` are fixed at construction (`processor.go:178`, `:335`, `:447`).
- Construction already refuses a repeated rule ID: `create` -> `projectionContracts` -> `refuseRepeatedRuleIDs`
  (`processor.go:153`, `projection_contracts.go:76-81`, `:114-127`), naming the least such ID. Apply reuses it.
- `config.KeyFamily` (`config/key_family.go`) is on main: `Get`, `Put`, `Create`, `Delete`, `Names`; the handler runs
  on the config manager's watch goroutine and must not block (`:83-85`). The family is bound by `config.Manager.Start`,
  boot step 3 (`docs/boot.md:23-34`), before components are built (step 8) or started (step 10).
- `service.ComponentsImplementing[T]` finds composed components after step 8 (`service/rule_pack_bind.go:27-33`).
- `DecodeDefinition` already names `rules.<id>@<revision>` as a source (`definition.go:84-85`). Rule IDs are one KV
  token (`load.go:87`), so every ID is a valid family member name.

## 4. Consumers (symbol level)

| Consumer | Uses | After this change |
| --- | --- | --- |
| semteams | `rulepkg.NewConfigManager(logger)` (`cmd/semteams/main.go:142`), `config.WithKeyFamily(ruleManager.KeyFamily())` (`:666`), a `rule-config` service wrapping `Start(ctx, targets)` and `Stop` (`cmd/semteams/rule_config_service.go`), `ComponentsImplementing[rulepkg.HotReloadTarget]` (`:92`); `SaveRule`, `DeleteRule`, `ListRules`, `GetRule` through SemStreams' agent tools (pin `processor/agentic-tools/executors/rules.go:214-275`) | migrates its target discovery and boot ordering: `Start(ctx, processors)` with the one selected processor before `StartAll`, stopped before the processor, cleanup included if a later boot step fails; family registration and the four CRUD signatures unchanged (`GetRule`'s pointer, `ListRules`' map, `SaveRule(ctx, id, def)`); at cutover its tool output must describe saved, deleted or desired rules accurately, as the pin's executor says a saved rule "is now active" (D8) |
| semboids | `GetRuntimeConfig`, `ValidateConfigUpdate`, `ApplyConfigUpdate` bound on every boot (`internal/api/controls.go:7-11`, `componentregistry/register.go:59-63`); a toggle flips `enabled` on a rule pair, reading and replacing the full set (`internal/api/service.go:362-389`); its factory refuses a component that fails the interface assertion (`componentregistry/register.go:59-64`) | migrates: the required binding and the pair toggle to `Rules()` and `ApplyRules(defs)` (D8) |

Each runs one rule processor (semteams `configs/flow-bootstrap.json:271`, semboids `configs/flock.json:198`).

## 5. ADRs

| ADR | Binding here | Disposition |
| --- | --- | --- |
| 094 | "Rule definitions are the one live exception" (`:88-96`): the envelope is fixed; build and check a complete candidate; a rejected one leaves the previous set | ported now (its header's "Not ported yet" bullet is rewritten) |
| 094 | "Desired rules and activation truth use KV Watch" (`:98-121`): receipts, per-revision terminal outcomes, a catalogued activation bucket, boot incarnations | not ported [Q4 ruling: an explicit departure; never built at the pin, no reader] (D7) |
| 113 | A `Start` context bounds `Start` only | F2 |
| 111 | Records survive restarts; actions are at least once | Q1 ruling keeps records across edits |
| 108 | The processor shell and `component.Lifecycle` | unchanged |

## 6. Issues and PRs

- Open issues naming the package or the seam: #791 (this; `Closes`), #9 (epic; `Addresses`), #196 (lifecycleguard
  adoption: `ConfigManager` adopts it; stays open, other owners remain), #821 (listing omits an overwritten key: this
  design reads no listing, and P10 found the same class on the family watch's marker, which D6's boot check covers;
  stays open), #703, #714, #704 (later units; untouched), #820 (service docs;
  untouched).
- Forwards on #791: PR 7 (owner lane with its first submitter; edited cap key starts fresh; reload keeps cooldown and
  every-N; a disabled rule is not evaluated), PR 8 and PR 9 (semboids binds the controls), PR 10 (refuse hot-adding an
  entity rule without an entity input; no `UpdateWatchBuckets`), PR 11 (add and remove timer entries; delete a removed
  cron rule's record: settled by Q1 in favour of keeping it). Each is answered in `design.md`.
- Open PRs: Dependabot #760-#764 only; #761 (nats.go 1.56.0) would change the KV citation in F5 if it lands first.
  None touches `processor/rule` or `config`.
- Merge order: after PR 11 (merged, `0420a32d`). Merge `origin/main` before the final review.

## 7. Library behaviour this design relies on

- robfig/cron v3.0.1 adds and removes entries on a running timer, and `Stop` waits for a removed entry's running job:
  probes P6-P9 (`notes/probe-robfig-reload.md`).
- A family watch's end-of-snapshot marker is not a complete initial set: it came before a member being overwritten in
  23 of 2,000 runs on the configuration bucket (History 5) at the pinned server and client (P10). #821 measured the
  same class of omission on History 1 listings. Round 2's rule (the marker plus an entry at or past the family's last
  sequence read after the watch opened) passed P10 but is refuted by the judge's backlog witness, where it declares a
  set complete without a continuously present member (PR #827 comment 7324670927). Probes:
  `notes/probe-boot-boundary.md`.
- The check D6 uses, the family's last sequence read before the watch opens and again after the marker, with startup
  failing unless both are equal, failed startup on that witness in every run and matched an independent record of
  acknowledged writes in every complete verdict (P13-P17, `notes/probe-boot-cut.md`). The bucket has no age or TTL
  limit (`config/manager.go:200-204`).
- Delivery after the snapshot is not promised forever: a watch can be lost, which `config.Manager` logs and reports
  in `Health` (`config/manager.go:670-690`). No change arrives through a lost watch; before the initial set completes,
  `WaitInitial` returns an error and the rule manager's `Start` fails.
