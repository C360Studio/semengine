# Proposal: hierarchy-inference-plain-134

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:6ee9477987cf

Track: `quick`: unexported code and tests in one package, `graph/inference`; no spec Requirement, capability or
exported signature changes. Decision 2 changes what `AddToContainers`' doc comment says about its error, which is
listed for the approval. Closes #134.

## Why

Issue #134 lists eleven findings in `graph/inference`. Checked against `main` at `de04db2b`:

- Items 1 to 4 were fixed in pull request #93 (comment of 2026-10-09). Items 5, 7 and 11 went with the inverse
  `contains` edges (ruling M, comment of 2026-10-09): `hierarchy.go` has no inverse lookup, `EntityStore` has only
  `CreateEntity`, and no `TripleAdder` exists in the tree.
- **Item 6 remains.** `AddToContainers` parses the ID three times: in `isContainerEntity` (`hierarchy.go:92`), inside
  `ValidateEntityIDAuthority` (`:145`, `pkg/types/entity_id_authority.go:36`) and again at `:151`. The branch at
  `:152-155` cannot run: an ID that does not parse already returned at `:145`.
- **Item 8 remains.** When one container's birth fails, the loop (`:171-179`) still births the other containers for a
  birth graph-ingest will refuse, then joins every error.
- **Item 9 remains.** Three one-line `build*ContainerID` helpers (`:205-223`) and `ensureContainerAndReturnEdge`
  (`:227-235`) wrap one loop body.
- **Item 10 remains.** In `hierarchy_attack_test.go`, `TestAttack_IsContainerEntity_Concurrent` and
  `TestAttack_ContainerEntityVariants` run a pure function from many goroutines and repeat
  `TestIsContainerEntity_Detection`; `TestAttack_CancelledContext` asserts nothing; `TestAttack_GoroutineCount` wraps
  calls that start no goroutine; `TestAttack_LargeEntityBurst` repeats
  `TestAttack_ConcurrentBirthsCreateEachContainerOnce`.

## What changes

- `AddToContainers` parses the ID once. An ID that does not parse, a container (reserved instance token) or an ID
  whose `Org` or `Platform` differs from the deployment's returns no statements, as today.
- The three levels' container IDs and predicates are rows of the `levels` table; the loop body creates the container
  and builds the membership statement. `ensureContainerExists` stays: it owns the `ErrKVKeyExists` reading.
- On a failed container birth the call returns at once (decision 2).
- `TestBuildContainerIDs` checks the IDs through `AddToContainers`' created containers instead of the removed helpers.
- The five attack tests above are deleted; the variant rows the detection table lacks (`groups`, `grouped`,
  `containers`, `levels`, `GROUP`, a padding token outside the instance position) move into it. The other four stay.
- The `graph/inference` admission-ledger row's contract follows decision 2.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Decision 1: how the authority check reads the parsed ID.** Recommended: compare `parsed.Org` and
  `parsed.Platform` with the deployment's pair directly, one parse in all. Other option: keep calling
  `ValidateEntityIDAuthority`, the shared validator graph-ingest's gate uses
  (`processor/graph-ingest/authority_gate.go:52`), which parses a second time; the third parse and the dead branch
  still go.
- **Decision 2: what a failed container birth returns.** Recommended: the first failure, with no statements and no
  further container births. graph-ingest refuses the birth either way, classified transient, and the redelivery
  births the containers still absent (`graph-entity-writes`, "Birth with hierarchy fails closed", holds unchanged).
  Other option: keep joining every failure.

## Impact

`graph/inference/hierarchy.go`, its four test files, and the `graph/inference` row of `docs/admission-ledger.yaml`.
That file is shared with #930 (PR #1069), #635 (PR #1071) and #155 (PR #1072), each in a different row; no other open
pull request touches `graph/inference`. No gate file. No consumer named by `docs/inventory-scope.md` constructs the
inference; graph-ingest is its only caller (`processor/graph-ingest/component.go:681`, `ingest.go:598`).
