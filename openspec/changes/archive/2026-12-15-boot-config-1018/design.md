# Design: boot-config-1018

Issue #1018. Base `de33178c`; every `file:line` is at that commit. Input: the design read on the issue (comment
7749650905). Its claims were checked in the code; D3 and the cost in D4 are additions to it.

## Context

- **Two reads of the live configuration at construction.** `NewComponentManager` (`service/component_manager.go:207-211`)
  takes components, security, model registry and streams (`:215-224`, `:236-246`); `NewMetrics`
  (`service/metrics.go:89-91`) takes security. A search of the non-test files in `service` for `GetConfig()` finds one
  other call, the `/services` handler (`service/service_manager_http.go:574`), which must stay live. So the issue's
  claim that no other constructor reads it holds.
- **The live configuration moves.** The watcher applies each stored key through `updateConfig` (`config/manager.go:822-828`).
  Its `platform` key is never applied, so the platform pair does not move that way.
- **Existing refusals.** An unstarted manager with a platform given (`service/component_manager.go:198-204`), and a
  platform other than the manager's (`checkPlatform`, `:259`).
- **Copying.** `Get` returns a clone (`config/config.go:78-82`). `Clone` falls back to a shallow copy when the value does
  not marshal (`config/config.go:137-158`), so a hand-edited copy holding malformed raw JSON would stay shared.
- **Validation.** `SafeConfig.Mutate` and `Update` run `Validate` (`config/config.go:85-134`). Nothing does for a
  `*config.Config` the caller edits.
- **What the documents promise.** `docs/boot.md:103-105` says a component write between steps 3 and 8 lands in this boot.
- **Consumers.** bbops applies its port flags to the live manager, then builds a second, unstarted manager for the
  constructors, which is refused (`internal/host/runtime.go:231`, `:360` at `9225f59a`). semsource admits discovered
  components before it reads the effective configuration (`cmd/semsource/run.go:174`, `:430` at `5f26bc66`), so D4's
  order suits it as it is.

## Goals / Non-Goals

Goals: one configuration for everything built at boot; the manager stays live. Non-goals: the `services` argument of
`ConfigureFromServices`, which stays the caller's; a check that it matches `BootConfig.Services`; `/services` learning
about one-run overrides; any change in `config`.

## Decisions

**D1. An optional `BootConfig *config.Config` on `service.Dependencies` (recommended).** Nil reads the live manager, as
today. Set, both constructors read their own copy of it. Cost: one exported field; blast radius: two constructors;
forecloses nothing. Alternative: `(*config.Manager).FrozenSnapshot`, a detached manager with `Started()` true and no
bucket. It gives `Started` a second meaning, `PutComponentToKV`, `Health` and the watches each need a rule for it, and
one `Manager` field cannot be both the frozen and the live one. Adopter seam: a product that does nothing keeps today's
behaviour and today's gap. A product's own service constructor receives the field in its `Dependencies` and must read
it itself; the field's doc comment says so.

**D2. `BootConfig.Platform`'s org and ID must equal the manager's, always (recommended).** The refusal is of the invalid
class, names both pairs and comes before any component factory. `deps.Platform` keeps its own two checks unchanged, so
all three agree whenever it is set. A nil `deps.Manager` is still refused by `NewComponentManager`. Alternative: compare
only when `deps.Platform` is set; a foreign copy then passes when it is empty, which no caller needs. `NewMetrics` does
not check: it uses no platform, and no composition is made without the component manager.

**D3. `NewComponentManager` validates its copy with `config.Config.Validate` (recommended).** An invalid copy, or one that
cannot be copied, is refused before any component factory, with the cause in the error. This keeps the promise the live
path already gives. Cost: the TLS files named in the configuration are checked once more. Alternative: document that the
caller validates; a missed call then surfaces as a later failure, or not at all. The caller's value is never changed
(`Validate` lowercases the org in place, so it runs on the copy).

**D4. `docs/boot.md` step 8, `service/README.md`, `service/doc.go` and the smoke stack pass `BootConfig: effective`
(recommended).** Cost: a component stored after step 4 now waits for the next boot; steps 3 and 4 say so. Alternative:
describe the field as optional only; the documented boot keeps the gap.

## Risks / Trade-offs

- A caller passes `effective.Services` from one copy and `BootConfig` from another. Nothing detects it, as nothing
  detects `cfg.Services` today; the page's table of silent mistakes names it.
- A one-run override of a service's settings makes `/services` report a pending change for the whole run. It is true,
  and it happens today for any services argument that differs from the stored one.
- Examples cover the inputs: one optional value, one comparison of two fields and one validation, with no history.
  Generated checks would add nothing.

## Migration Plan

None needed. bbops passes its captured copy and its live manager, and drops the second manager.

## Open Questions

None.
