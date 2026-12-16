# Proposal: vocabulary-contradiction-882

Approved-by:

Track: `design` (adds three Requirements to `vocabulary-packs`). Closes #882. Milestone `v0.1.0-alpha.18`, third in its
order. Scope: the [owner ruling of 2026-12-06](https://github.com/C360Studio/semengine/issues/882#issuecomment-7466327827).
No gate file changes.

## Why

A process has one vocabulary, and several packages and packs register into it. When two of them give the same
predicate different details, the later one wins and nobody is told: a pack can change another pack's data type, IRI
or search role. The ruling keeps the one vocabulary and refuses the contradiction.

## What changes

- A later registration of a predicate may fill a detail the earlier one left empty. One that would change a set detail
  is refused, naming the predicate, the field, the value in place and the value refused. Nothing it carried is kept.
- The same rule covers an entity type's description and class IRI. Its superclasses are still added together.
- `docs/contract.md` says that a process has one vocabulary, and that two that disagree need two deployments.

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

## Who is refused that succeeds today

Found by reading each project's source; none was built or run against this change. Design, Context, has the lines.

| Where | Refused | What to change |
| --- | --- | --- |
| SemEngine, production code | none | nothing |
| SemEngine, tests | 7 calls in 4 `vocabulary` test files | this change rewrites them |
| SemSource | `dc.terms.title` and `code.structure.belongs`, description only | drop its description of the first; keep one description of the second |
| SemVocab | none in its packs; one test expects the overwrite | the test, and the comments in `diekm.go` and `sensorml.go` |
| SemTeams, SemBoids, SemMachina, SemSPARQL | none | SemMachina's brief says later packs amend set details |
| bbops (`boxbotix/bbops`, not in `docs/inventory-scope.md`; read on request) | none | nothing |
| SemConnect (still on SemStreams) | none | three IRIs clash if it also loads SemVocab's `sensorml` pack |

SemSource is affected when it moves to a release with this change, not before.

## Impact

`vocabulary/registry.go`, `pack.go`, `entity_type.go`, their tests, `README.md`, `doc.go`, a new `MIGRATION.md`;
`docs/contract.md`; the `vocabulary` row of `docs/admission-ledger.yaml`, where #1007 edits another row. No exported
name or signature changes.
