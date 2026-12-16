# Design: vocabulary-contradiction-882

Issue #882. Base `5a6147e7`. Every `file:line` without a repository name is at that commit.

## Context

- **`Register`** (`vocabulary/registry.go:301-327`) starts from the stored metadata, applies the options over it,
  validates, and stores. Its comment (`:277-290`) documents overriding, and passing an explicit zero to clear a field.
  An invalid registration panics.
- **`RegisterPack`** (`vocabulary/pack.go:237-268`) works on a copy of both maps, and swaps them in after the prefix
  registrar succeeds. `stagePredicateSpec` (`:311-374`) overwrites each field the pack sets; a zero value in a pack
  means "not given". An error leaves everything unchanged.
- **Entity types**: `RegisterEntityType` (`vocabulary/entity_type.go:103`) and `stageEntityTypeSpec`
  (`pack.go:376`) overwrite the description and class IRI and merge the superclasses.
- **Prefixes** already refuse a second namespace (`vocabulary/export/prefix.go:45-49`).
- **Already refused, unchanged:** a predicate both symmetric and with an inverse, and an inverse that points elsewhere
  (`registry.go:348-384`).
- **Production registrations here** are the six `init` functions of `vocabulary`; no predicate appears twice.
- **Tests here.** A copy of the tree that logged each changed field ran every unit test. The calls that change one:
  `registry_test.go:213`, `:239`, `:289`, `lookup_iri_test.go:43`, `:95`, `projection_test.go:53`,
  `entity_type_test.go:99`. Integration tests were not run with it; task 1.4 runs them.

Consumers, each read at its `main` with a parser that lists every registered name and its options, then by hand where
the name is computed. None was built or run.

| Repository | Names registered more than once, or also by SemEngine |
| --- | --- |
| semsource `b387cb23` | `dc.terms.title` (`source/ast/vocabulary.go:297`): same data type, IRI and alias as SemEngine's (`vocabulary/labels.go:17`), another description. `code.structure.belongs` (`source/ast/vocabulary.go:104`, `source/vocabulary/predicates.go:136`): two descriptions, all else equal. Both packages are in its binary (`cmd/semsource/run.go:19`, and its handlers) |
| semteams `6d329c7f` | `agent.run.origin-entity-id` (`internal/agentic/agentrun/agentrun.go:105`, no details; `internal/agentic/vocab/register.go:490`): a fill |
| semboids `b152b66d` | its two predicates, by the same call twice: equal |
| semmachina `4812ac1d` | one pack, repeated: equal. `internal/vocabulary/registration_test.go:138` registers opaque `false` and then `true`: a fill. `docs/proposals/semvocab-ruleset-packs.md` §2 says later packs amend non-empty fields |
| semvocab `3faba58b` | none across its packs. `packs/registration_test.go:404-451` expects a changed description, class IRI and predicate IRI to succeed; `packs/diekm/diekm.go:53-55` and `packs/sensorml/sensorml.go:57-59` describe it |
| semsparql `e7f827c4` | tests only, equal details |
| semconnect `d0d06e00` | none. If it also loads SemVocab's `sensorml` pack, the IRIs of `sensorml.process.attached-to`, `sensorml.process.position` and `sensorml.capability.value` differ |
| boxbotix/bbops `c5e0eda3` (its PR 118, on v0.1.0-alpha.17.1) | none. Its host registers three packs (`internal/host/config.go:634-640`): `internal/uxsvocab/uxs_pack.json`, `internal/control/vocab.go:177` and `internal/copvocab/cop_pack.json`. No predicate or entity type is in two of them, and none is SemEngine's. Its `main`, `dd29fcf2`, has the same three |

## Goals / Non-Goals

Goals: no registration changes a set detail; a refusal says enough to find both sides. Non-goals: a scoped registry;
checking a set of packs against each other before registering (SemVocab's, per the ruling); saying which package
registered the value in place; prefixes.

## Decisions

**D1. `Register` and `RegisterEntityType` panic, `RegisterPack` returns an error (recommended).** It is how each
reports an invalid registration now. The alternative, an error result on `Register`, compiles at every existing call
and is ignored there, so the refusal would be silent in exactly the code it is for. Adopter seam: a developer who
never read this sees the panic the first time the program starts, with the predicate, field and both values.

**D2. A field is set when it is not its zero value, and any change to a set field is refused (recommended).** So
`WithRuleOpaque(false)`, `WithWeight(0)` or `WithDescription("")` over a set value is refused in code. In a pack a zero
still means "not given", as today, so a pack that writes `rule_opaque: false` over an opaque predicate is accepted and
the predicate stays opaque. A first registration with an explicit zero counts as empty, so a later one may fill it.
The alternative, remembering that a zero was given, needs a set-flag per field in an exported struct.

- The alias is set as a whole: once a predicate is an alias, its type and its priority are both set, zero included,
  because priority 0 is the highest and not an absence. A pack that repeats an alias must repeat its priority.
- A projection is one field, compared step by step.
- A weight that is not a number equals itself, so repeating a registration stays harmless.

**D3. Every field counts, description, units and range included (recommended).** The ruling says "a predicate's
field". The alternative exempts the three that only people read; SemSource would start unchanged, and which text wins
would still depend on package load order.

**D4. Entity types: description and class IRI follow D2; superclasses still merge (recommended).** Adding a superclass
contradicts nothing, since a type can have several. The alternative leaves the class IRI overwritten, so a lookup by
the earlier IRI stops finding the type.

**D5. One comparison, used by all four paths.** It takes the stored and the new metadata and lists every contradicted
field in declaration order. It runs after validation and before anything is stored, and for a pack before the prefix
registrar. Field names in the message are the pack file's keys (`data_type`, `iri`, `class_iri`), which both kinds of
caller can map to their option. Example:

```text
register predicate "dc.terms.title": already registered with a different value: description is "A", refused "B"
```

## Proof

- A table test over every field of both metadata types, through code and through a pack: fill accepted, repeat
  accepted, change refused naming predicate, field and both values, stored metadata unchanged. A second check reads
  the struct's fields and fails when one is missing from the table, so a new field cannot be left out.
- A pack whose last entry contradicts leaves the predicates, entity types and prefixes as they were.
- Order matters here, so a generated test registers random sequences and compares the registry with a reference model
  (a map from predicate and field to the first non-empty value) after each step. `TestPropLookupByIRIRoundTrip`
  becomes that test for IRIs. Named cases for fill, repeat and refusal run before it.

## Risks / Trade-offs

- A product meets its contradictions one start at a time, since the first refused predicate stops it.
- Two packages that register in `init` load in an order Go derives from imports, so either side may be the one named
  as refused. Both values are in the message.
- Merge order: #1007 and the #885 change land first. #1007 shares only `docs/admission-ledger.yaml`, in other rows.

## Migration Plan

`vocabulary/MIGRATION.md` states the rule, the table above, and each project's edit. Nothing stored changes: the
vocabulary is in memory only.

## Open Questions

None beyond the decisions listed in the proposal.
