# Design: add-typed-payload-key

Issue #837, owner ruling 2026-12-02 (option A). Base `2a64f65b`. Paths are `processor/rule/` unless named.

## Context

- **The key.** `readMessage` works the key out once per message, beside its rule fields (`message_path.go:59-62`).
  `messageKey` keys only a `*message.GenericJSONPayload` whose `entity_id` is a string, checks it with
  `types.ValidateEntityID`, and returns `""` for every other message, a typed payload with an `entity_id` rule field
  included (`message_path.go:64-83`). Spec: `rule-processor`, "A message's entity ID decides its stored state".
- **What the key buys.** A keyed message is evaluated over its record, read before and saved after; an unkeyed one over
  a fresh record never read or saved (`message_path.go:92-102`). The firing cap defaults to 3 and never resets
  (`fire.go:221-234`; `rule-firing` spec, "No action runs more than its cap"). `lifecycle_transition` refuses with no
  entity (`builtin_lifecycle.go:55-57`). The unkeyed Warn's remedy names only `core.json.v1` (`message_path.go:258-276`).
- **Interfaces that already state an entity.** `graph.Graphable` (`graph/graphable.go:54-60`: `EntityID`, `Triples`),
  `message.Storable` (`message/storable.go:63-73`), `lifecycle.Participant` (`pkg/lifecycle/participant.go:28-32`),
  and the in-tree payloads `inference.ContainerEntity`, `lifecycle.HarnessEntity`, `objectstore.StoredMessage`
  (`git grep -n 'EntityID() string'`). Each says which graph entity its facts or stored data describe.
- **Why the pin kept them apart.** SemStreams keyed only generic JSON and every typed payload by its message ID, and
  says a typed-payload state identity "is a separately reviewed design — not a side effect"
  (`processor/rule/message_handler.go:411-432` at `8b99efe9`, read with `gh api`). The message-input design left
  `graph.Graphable` keying out as something that "forecloses nothing if added later"
  (`openspec/changes/archive/2026-11-30-rule-core-09-message-input/design.md:53`).
- **Payload capabilities.** Optional payload behaviours live in `message`, found by type assertion: `RuleReadable`
  (`message/rule_readable.go:56`), `IndexingProfiler` (`message/behaviors.go:27`), listed in `message/doc.go:22-45`
  and `message/README.md:70`. `processor/rule` already imports `graph` and `message` (`go list -f '{{.Imports}}'`).
- **Consumer.** SemBoids publishes `lingered` as generic JSON keyed by the boid's entity ID
  (`semboids/internal/sim/component.go:688-696` at `1fbc86a`, read-only). Its zone and boid payloads implement
  `graph.Graphable` (`internal/zone/payload.go:25`, `internal/boidgraph/payload.go:48`). No other consumer is named.
- **Overlap.** `gh pr list --state open`: none.

## Goals / Non-Goals

Goals: key a typed payload that states its entity for rules, with the same record, gates, cap, `$state`, lifecycle
actions, metrics and notification as a keyed generic message. Non-goals: keying by `EntityID()`; `$entity.` in message
rules (still refused, `rule-core-09` D2); any change to generic JSON keying, the entity input or the stored format.

## Decisions

**D1. Which payloads are keyed.** (c, recommended) a new one-method interface `message.RuleKeyed` with
`RuleEntityID() string`, beside `RuleReadable`. Only a payload whose author adds it is keyed. Cost: one interface, one
type assertion, about ten production lines; a payload that is also `Graphable` spells its entity twice, usually
`return p.EntityID()`. The two can differ on purpose: a zone event is about a boid, not the zone. Forecloses nothing:
(b) can be added later without breaking anyone. (a) `graph.Graphable`: every graph payload is keyed, and a payload
wanting only a key must invent `Triples()`, which graph-ingest writes as facts if the message reaches it. (b) a
one-method `EntityID() string` contract: every `Graphable`, `Storable` and lifecycle participant read by a rule becomes
keyed on upgrade, with no change of theirs. Its rules would then start holding cooldowns and stop each action after its
third firing for one entity, forever unless `max_iterations` is 0: a silent change for a migrating SemStreams pack,
whose pin never keyed them. (d) do nothing: issue option B, which the owner did not choose.
Adopter seam: a payload author must know two things: implement `RuleKeyed` (as well as `RuleReadable`), and that a
keyed message is capped per entity, the same as generic JSON. Doing nothing leaves the message unkeyed, as today: each
rule logs one Warn naming the payload type and, after this change, `message.RuleKeyed` as the remedy, and
`semengine_rule_messages_total` counts it `keyed="false"`. A compile-time check is open to them
(`var _ message.RuleKeyed = (*T)(nil)`).

**D2. A key the payload offers but cannot back.** (a, recommended) `RuleEntityID()` goes through the same
`types.ValidateEntityID` check as a generic string `entity_id`; an empty or malformed key fails each rule's evaluation,
classified invalid, before any action, and a JetStream message is terminated `reason="invalid"`. One path for both
payload kinds; a producer bug is loud. (b) an empty return means unkeyed, as a generic payload without `entity_id`:
lets one type carry keyed and unkeyed messages, but a forgotten field silently drops the cap, which the Warn says only
once per rule. Forecloses: (a) can relax to (b) later; the reverse would start terminating messages that worked.

**D3. Precedence.** A `*message.GenericJSONPayload` is keyed by its `entity_id` as today, checked first; it does not
implement `RuleKeyed`. A typed payload's rule fields never key it, as today. No choice here; stated so the test pins it.

## Invariants

- One entity, one record: a generic message with `entity_id` E and a typed message whose `RuleEntityID()` is E are
  evaluated over the same record `<pack>.<rule>.E` and run on E's lane (spec delta, "A typed and a generic message for
  one entity share a record").
- A typed payload not implementing `RuleKeyed` is unkeyed, whatever its fields and other methods (spec delta, "A typed
  payload is keyed only through `RuleKeyed`").

Examples suffice, no generated checks: the key is one type switch with three outcomes, each a named scenario.

## Risks / Trade-offs

- Two spellings of an entity on a payload that is both `Graphable` and `RuleKeyed`. Accepted: they answer different
  questions (which entity the facts describe; whose rule state the message changes), and D1 (b) stays open.
- A converted payload inherits the cap that never resets. Unchanged from generic JSON; the guides already say it.

## Migration Plan

Additive. Existing packs see no change. SemBoids converts `lingered` under its issue 13 by implementing `RuleReadable`
and `RuleKeyed`; its records keep their keys, so a pack mid-conversion keeps one record per boid (Invariants).

## Open Questions

None beyond D1 and D2, each with its recommended option above.
