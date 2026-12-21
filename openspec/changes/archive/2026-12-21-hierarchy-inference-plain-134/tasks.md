# Tasks: hierarchy-inference-plain-134

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:6ee9477987cf`:
  <https://github.com/C360Studio/semengine/pull/1073#issuecomment-7917158636>

## 1. The change

- [x] 1.1 Decision 2 first: rename `TestAddToContainersReportsEveryFailure` to
  `TestAddToContainersStopsAtFirstFailure` and make it also require that no container after the failed one is created;
  it fails on `main`'s code, output on the pull request. Then `AddToContainers` returns on the first failed container
  birth, and its doc comment says so. Check: the test passes; `go test -race ./graph/inference/ ./processor/graph-ingest/`.
- [x] 1.2 `AddToContainers` parses the ID once and checks authority as decision 1 rules; the `build*ContainerID`
  helpers and `ensureContainerAndReturnEdge` fold into the `levels` table and the loop; `TestBuildContainerIDs` reads
  the IDs from the containers a birth creates. Check: `git grep -n -E
  'build(Type|Taxonomy|Source)ContainerID|ensureContainerAndReturnEdge' graph/` prints nothing; the tests of
  `graph/inference` that name an invalid ID, a container ID and a foreign authority pass, and a mutation check removing
  the authority comparison is detected by `TestAddToContainersSkipsForeignAuthority`.
- [x] 1.3 Delete `TestAttack_IsContainerEntity_Concurrent`, `TestAttack_ContainerEntityVariants`,
  `TestAttack_CancelledContext`, `TestAttack_GoroutineCount` and `TestAttack_LargeEntityBurst`; move the variant rows
  the proposal names into `TestIsContainerEntity_Detection`. Check: `go test ./graph/inference/`; the coverage floor
  holds (`task cover:check`).
- [x] 1.4 The `graph/inference` admission-ledger row's `contract` says what decision 2 rules. Check: `task verify`
  passes on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Done: [review record](https://github.com/C360Studio/semengine/pull/1073#issuecomment-7928396152)
- [x] 2.2 Archive: `openspec archive hierarchy-inference-plain-134` in one documents-only commit. Check:
  `task spec:check`.
