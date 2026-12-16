# Proposal: vocabulary-contradiction-882

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:212b1a4691e2

Track: `design` (adds four Requirements to `vocabulary-packs`). Closes #882. Milestone `v0.1.0-alpha.18`, third in its
order. Scope: the [owner ruling](https://github.com/C360Studio/semengine/issues/882#issuecomment-7466327827). No gate
file changes.

## Why

A process has one vocabulary, and several packages and packs register into it. When two of them give the same
predicate different details, the later one wins and nobody is told: a pack can change another pack's data type, IRI
or search role. The ruling keeps the one vocabulary and refuses the contradiction.

## What changes

- A later registration of a predicate may fill a detail the earlier one left empty. One that would change a set detail
  is refused, naming the predicate, the field and both values. Nothing it carried is kept.
- Once a predicate names another as its inverse, that other one cannot later be given a different inverse. Today it
  can, and repeating the first registration then fails.
- The same rule covers an entity type's description and class IRI. Its superclasses are still added together.
- `docs/contract.md` says that a process has one vocabulary; two that disagree need two deployments.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A refusal in code stops the program; a refusal in a pack is an error** (recommended): the same as every other
  invalid registration today. Many registrations run while the program is loading, where no caller could read an
  error. The other option returns an error from both, which every existing call would silently ignore (D1).
- **Setting a detail back to empty, false or zero is refused too** (recommended): it changes a set value. Today it is
  the documented way to clear one, and no project read uses it. The other option keeps that way to undo another
  registration's detail (D2).
- **Descriptions count like every other detail** (recommended, and what the ruling says): the cost is that SemSource
  stops at start until it removes two descriptions (below). The other option lets the last description win, and the
  text shown still depends on the order packages load (D3).
- **Entity types follow the same rule** (recommended): two class IRIs for one type is the same silent change. The
  other option leaves the later one winning there (D4).
- **The registration that breaks an inverse pair is the one refused** (recommended): so repeating an earlier one stays
  harmless, as the ruling requires. The other option accepts it and fails the earlier pack when it is repeated (D6).

## Who is refused that succeeds today

Found by reading source, not running it; lines are in the design. The inverse rule refuses nothing in any of them.

| Where | Refused | What to change |
| --- | --- | --- |
| SemEngine, production code | none | nothing |
| SemEngine, tests | 7 calls in 4 `vocabulary` test files | this change rewrites them |
| SemSource | `dc.terms.title` and `code.structure.belongs`, description only | drop its description of the first; keep one description of the second |
| SemVocab | none in its packs; one test expects the overwrite | the test, and the comments in `diekm.go` and `sensorml.go` |
| SemTeams, SemBoids, SemMachina, SemSPARQL, bbops (read on request; not in `docs/inventory-scope.md`) | none | SemMachina's brief says later packs amend set details |
| SemConnect (still on SemStreams) | none | three IRIs clash if it also loads SemVocab's `sensorml` pack |

SemSource is affected when it moves to a release with this change.

## Impact

`vocabulary/registry.go`, `pack.go`, `entity_type.go`, their tests, `README.md`, `doc.go`, a new `MIGRATION.md`;
`docs/contract.md`; the `vocabulary` row of `docs/admission-ledger.yaml` (#1007 edits another). No exported change.
