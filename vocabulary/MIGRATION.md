# Consumer migration: `vocabulary`

For developers of products that register predicates, entity types or packs. It says what to change before you upgrade
to a release where a registration can no longer change an earlier one. Nothing here was run against your code: it comes
from reading it.

## What changed

A process has one vocabulary. Until now, when two registrations gave one predicate different details, the later one
won and nobody was told. Now the later one may only fill a detail that is still empty, and changing a set one is
refused:

- `vocabulary.Register` and `vocabulary.RegisterEntityType` panic. When you register from an `init` function, the
  program stops before `main` runs.
- `vocabulary.RegisterPack` returns an error and registers nothing from that pack.

The message names the predicate, the detail and both values:

```text
register predicate "dc.terms.title": already registered with a different value: description is "Human-readable title/name of the entity (display label, not an identity)", refused "Human-readable entity name"
```

Every detail counts, descriptions, units and ranges included. Registering the same thing again still works, and an
entity type's superclasses are still added together. Nothing stored changes: the vocabulary is in memory only.

## What you must change before you upgrade

Go through every predicate and entity type that your program registers twice, or that SemEngine registers too
(`dc.terms.title`, `core.identity.alias`, `graph.rel.contains`, `rule.action.capped` and the `hierarchy.*` and
`lifecycle.transition.*` predicates). Remove each detail that differs from the first registration.

- **SemSource must change two descriptions, or it stops at start.** In `source/ast/vocabulary.go:297` it registers
  **`dc.terms.title`** with its own description, and SemEngine has already registered one: delete the
  `WithDescription` line and keep the rest. It registers **`code.structure.belongs`** twice with two descriptions
  (`source/ast/vocabulary.go:104` and `source/vocabulary/predicates.go:136`): keep one description, or use the same
  text in both. Every other detail agrees. Read at `b387cb23`.
- **SemVocab** changes no pack. `packs/registration_test.go:404-451` expects a changed description, class IRI and
  predicate IRI to be accepted, and the comments at `packs/diekm/diekm.go:53-55` and
  `packs/sensorml/sensorml.go:57-59` say the last writer wins. Read at `3faba58b`.
- **SemMachina** changes no code. `docs/proposals/semvocab-ruleset-packs.md`, section 2, plans on later packs amending
  details that are set: a world or ruleset pack can now only fill empty ones. Read at `4812ac1d`.
- **SemConnect** changes nothing. If it later loads SemVocab's `sensorml` pack beside its own registrations, the IRIs
  of `sensorml.process.attached-to`, `sensorml.process.position` and `sensorml.capability.value` differ and one side
  has to give way. Read at `d0d06e00`.
- **SemTeams** (`6d329c7f`), **SemBoids** (`b152b66d`), **SemSPARQL** (`e7f827c4`) and **bbops** (`c5e0eda3`) change
  nothing.

## Less obvious cases

- **Clearing a detail.** `WithRuleOpaque(false)`, `WithWeight(0)` or `WithDescription("")` used to clear what an
  earlier registration set. It is refused now. *Do:* change the registration that sets it.
- **An empty value counts as "not given" the first time.** If one registration says `WithRuleOpaque(false)` and a
  later one says `WithRuleOpaque(true)`, the predicate becomes opaque, and running the first one again is refused.
  *Do:* leave the option out when you mean the default.
- **Aliases in packs.** A pack that repeats an alias must repeat its `alias_priority`. Left out, it means 0, the highest
  priority, and is refused when the registered priority is another.
- **Inverses.** Once a predicate names another as its inverse, that other one cannot be given a different inverse.
  *Do:* let the two halves of a pair name each other.
- **Symmetric predicates.** A symmetric predicate is its own inverse. Making a predicate symmetric after another has
  named it as its inverse is refused, and so is the other order. No product listed above registers a symmetric
  predicate. *Do:* give the pair two predicates that name each other, or keep one symmetric predicate.
