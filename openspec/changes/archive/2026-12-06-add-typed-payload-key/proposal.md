# Proposal: add-typed-payload-key

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:589bfd9bdb17

Track: `design` (new exported surface: one payload interface). Changes `rule-processor`. Closes #837. Milestone
`v0.1.0-alpha.12`.

## Why

A rule keeps a record per entity only for a message it can key. Today only generic JSON (`core.json.v1`) with a string
`entity_id` is keyed; every typed payload is unkeyed, so cooldown, the firing cap, `$state` and the lifecycle actions
never apply to it. SemBoids' `predator-cull` rule needs all four on its `lingered` zone events, and SemBoids' issue 13
asks it to move those events to a registered typed payload. Converting today would leave the rule unable to cull
anything. The owner ruled on #837 (2026-12-02, option A): a registered typed payload that states its entity is keyed by
it, as generic JSON is; generic JSON keeps working as today.

## What changes

The `message` package gains one optional payload interface beside `RuleReadable`: `RuleKeyed`, with one method,
`RuleEntityID() string`. The rule processor keys a message whose payload implements it by what that method returns,
read once when the message is read. The key passes the shared entity-ID check exactly as a generic `entity_id` does;
one that fails it, an empty string included, fails each rule's evaluation as invalid before any action, and a
JetStream message is terminated with `reason="invalid"`. A keyed typed message then gets everything a keyed generic
message gets: its record read before the actions and saved after, cooldown, `fire_every_n_events`, the firing cap,
`$state`, the lifecycle actions, the `keyed="true"` count and the key in the rule-event notification.

Nothing else changes. A payload that only has `EntityID()` (a `graph.Graphable` or `message.Storable`) stays unkeyed,
as does a typed payload whose rule fields hold an `entity_id`. `$entity.` stays refused in message rules. The unkeyed
Warn's remedy names the new interface. The rule guides and `MIGRATION.md` say how to key a typed payload.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A typed payload is keyed only when its author adds a new method meant for rules, rather than through the existing
  method that names a payload's graph entity, which the ruling on #837 also offered. A message can be about another
  entity than the one its facts describe, and payloads that already name a graph entity keep behaving as today, so no
  existing rule over them suddenly stops after three firings of an action for one entity (D1).
- A typed payload that offers a rule key but returns an empty or malformed one is refused before any action runs, as a
  malformed generic `entity_id` is, rather than quietly evaluated with no record (D2).

## Impact

`message` (one interface, its doc), `processor/rule` (`messageKey`, the unkeyed Warn, tests), the rule README, guides
and `MIGRATION.md`, `message/README.md`, `docs/repository-map.md` and the admission ledger's `message` and
`processor/rule` contracts.
About 30 production lines and 150 test lines. No stored-format change: a typed key is an entity ID, like a generic one.
No `go.mod` change.

Not in scope: SemBoids' conversion (its issue 13), keying by `EntityID()` or `graph.Graphable`, and `$entity.` in
message rules. Merge order: no open pull request touches these files.
