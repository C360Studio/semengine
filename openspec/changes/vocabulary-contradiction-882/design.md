# Design: vocabulary-contradiction-882

Issue #882. Base `5a6147e7`. Every `file:line` without a repository name is at that commit.

## Context

- **`Register`** (`vocabulary/registry.go:301-328`) starts from the stored metadata, applies the options over it,
  validates, and stores. Its comment (`:279-291`) documents overriding, and passing an explicit zero to clear a field.
  An invalid registration panics.
- **`RegisterPack`** (`vocabulary/pack.go:237-266`) works on a copy of both maps, and swaps them in after the prefix
  registrar succeeds. `stagePredicateSpec` (`:298-363`) overwrites each field the pack sets; a zero value in a pack
  means "not given". An error leaves everything unchanged.
- **Entity types**: `RegisterEntityType` (`vocabulary/entity_type.go:103`) and `stageEntityTypeSpec`
  (`pack.go:365`) overwrite the description and class IRI and merge the superclasses.
- **Prefixes** already refuse a second namespace (`vocabulary/export/prefix.go:41-44`).
- **Already refused, unchanged:** a predicate both symmetric and with an inverse, and an inverse that points elsewhere
  (`registry.go:363-378`).
- **Production registrations here** are the six `init` functions of `vocabulary`; no predicate appears twice.
- **Tests here.** A copy that logged each changed field ran the unit tests (not the tool or `contract` packages). The calls:
  `registry_test.go:213`, `:239`, `:289`, `lookup_iri_test.go:43`, `:95`, `projection_test.go:53`,
  `entity_type_test.go:99`. Integration tests were not run with it; task 1.4 runs the rest.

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

**Inverses** in production code, read the same way, are all pairs whose halves name each other, so D6 refuses none:
`hierarchy` here (`vocabulary/hierarchy.go:21-64`), `agent.delegation.from` and `.to` in SemTeams
(`internal/agentic/vocab/register.go:245-255`, and one pair in a test), `sensorml.system.hosts` and
`sensorml.component.is-hosted-by` in SemVocab's pack and SemConnect. The other five repositories name none.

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

**D5. One comparison per metadata type, made before any check against the registry (recommended).** Standalone pack
validation stays first. Once the candidate is formed, the first changed set field is refused, before a check against
the registry can mask it. The message names the predicate or entity type, the field, the stored value and the proposed
one. All existing validation still runs before anything is stored, and a refused pack never reaches the prefix
registrar. The alternative, comparing after validation, hides the stored value: with `a` inverse `b` and `c` inverse
`d` stored, giving `a` the inverse `c` is reported as "`c` points to `d`, not `a`".

- A pack compares all its entries before it validates any of them against the registry. Otherwise a pack that pairs a
  new `n` with `a` is refused at `n`, and the change to `a` is not named. `RegisterPack` already validates every entry
  in a second pass (`pack.go:280`), so the earlier per-entry validation (`:358`) gives way to the comparison.
- Field names are the pack file's keys, which map to the options in code. Example:
  `register predicate "x.y.z": already registered with a different value: data_type is "int", refused "float"`

**D6. Refuse a new inverse that conflicts with an existing declaration pointing to this predicate (recommended).** The
check today follows only the inverse the new registration names (`registry.go:374-378`). So `a` inverse `b`, then `b`
inverse `c`, is accepted, and repeating the first is refused. The check also reads the stored entries, with no second
index, and refuses when one other than the named inverse points here. The alternative leaves the earlier pack unsafe
to repeat. Two predicates may still name the same third while it names none, as today; repeating either is safe.

Both were tried on a throwaway copy of the base: the examples behaved as described through a pack, and the two
single-predicate ones through code; unit tests outside `vocabulary` passed (tool, `contract`, `scorecard` not run).

## Proof

- Table-test each configurable field through its supported paths, including zero, repeat, fill, refusal and unchanged
  state. A refusal names the key, the field and both values.
- The D5 example through a pack and through code: refused naming `inverse_of`, `b` and `c`, and `a` still has inverse
  `b`. The pack that pairs a new predicate with `a`: refused naming the change to `a`.
- The D6 sequence through both paths: the second registration is refused, and the first then repeats without error.
- A pack whose last entry contradicts leaves the predicates, entity types and prefixes as they were.
- Order matters here, so a generated test registers random sequences, inverses included, and compares the registry
  after each step with a reference model: the first non-empty value of each field. `TestPropLookupByIRIRoundTrip`
  becomes that test for IRIs. The named cases above run before it.

## Risks / Trade-offs

- A product meets its contradictions one start at a time, since the first refused predicate stops it.
- Go derives the order of `init` from imports, so either side of a contradiction may be the one refused.
- Merge order: #1007 and the #885 change land first. #1007 shares only `docs/admission-ledger.yaml`, in other rows.

## Migration Plan

`vocabulary/MIGRATION.md` states the rule and each project's edit. The vocabulary is in memory only.

## Open Questions

None beyond the decisions listed in the proposal.
