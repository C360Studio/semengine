# Design: feat-875-declare-catalog-buckets

## Context

Opened in this session at `76b86028`:

- A `kv-write` port performs no write: each owner opens its buckets by name through `kvcatalog.EnsureCatalogBucket`
  (`processor/graph-ingest/component.go:619,648`, `processor/graph-index/index.go:69,78`,
  `processor/graph-clustering/component.go:209`, `processor/graph-embedding/component.go:442,446`,
  `processor/rule/processor.go:372`, and the follower's readiness key, `graph/follower/follower.go:201`).
- The composition check sees only declared ports. Two `kv-write` ports on one bucket make
  `validateKVWriters` fail the graph build (`internal/flowgraph/flowgraph.go:631-637,185-191`), which
  `composition.Analyze` reports as an error-severity finding (`composition/analyze.go:62-75`,
  `composition/findings.go:78-91`), and an error finding refuses boot (`service/component_manager.go:386-410`). #875
  calls it a warning; it is a refusal. A `kv-write` port nothing watches or reads is a warning-severity
  `optional_index_unwatched` orphan (`internal/flowgraph/flowgraph.go:826-828`).
- Today: graph-ingest requires `ports.outputs` to be exactly a `kv-write` of `ENTITY_STATES`
  (`processor/graph-ingest/config.go:33-60,99-103`); graph-index requires exactly its four indexes and calls
  `NAME_INDEX` and `GRAPH_INDEX_RECORDS` internal (`processor/graph-index/config.go:59-104`, `index.go:52-55`);
  graph-clustering and graph-embedding refuse any output (`processor/graph-clustering/config.go:67-73`,
  `processor/graph-embedding/config.go:54-59`) and their `DeclarePorts` returns none
  (`processor/graph-clustering/component.go:74-80`). Each `DeclarePorts` and factory share one `resolveConfig`, so
  `OutputPorts` reports what `DeclarePorts` predicts (`processor/graph-index/component.go:97-150`).
- Shared buckets: `GRAPH_STATUS`'s catalog row names four producers, one key each (`graph/kvcatalog/kvcatalog.go:87`),
  and every follower writes it, graph-lexical's included; `RULE_STATE` keys every record `pack.rule.entity`
  (`processor/rule/state_tracker.go:144-156`), and a stack runs one rule processor per pack.
- `COMMUNITY_SUMMARIES` is catalogued to graph-clustering (`kvcatalog.go:188`) but nothing writes it.

## Goals / Non-Goals

Goals: every catalog bucket a component alone writes is a `kv-write` output its `DeclarePorts` returns whatever the
configuration says; no configuration lists one; the composition check refuses a second writer, two instances of one
component included. Non-goals: input declarations for direct bucket reads (not ruled); changing the composition check.

## Decisions

**D1. Shared buckets.** (a, recommended) Declare only buckets one component writes; `GRAPH_STATUS` and `RULE_STATE`,
which several writers share by design under their own keys, stay undeclared, and the Requirement names them. The
ruling's own list leaves `GRAPH_STATUS` out: it says graph-lexical "writes no bucket", and graph-lexical writes its
readiness key there. (b) Declare them too: every stack with two followers or two rule packs fails to boot, so the
composition check would need a shared-bucket exemption read from the catalog, new mechanism the ruling did not ask
for. Adopter seam: a new owner (#869, #870) declares its own buckets and nothing for readiness; doing nothing leaves
its buckets invisible to the check, as graph-clustering's are today.

**D2. A configuration that still lists the buckets.** (a, recommended) graph-index and graph-ingest refuse any
`ports.outputs`, naming the fix ("graph-index declares its buckets itself; remove ports.outputs"), as graph-clustering
and graph-embedding already do: one rule in four owners, and a stale file fails at boot, loudly, once. (b) Accept a
list naming only the component's own buckets and ignore it: no file breaks, but a key with one legal value and no
effect stays, the cost option C was chosen to remove. Who lists them outside this repository was not measured (sister
repositories were not read); in it, `config/example_config.json` and tests do. Adopter seam: delete the `outputs`
block of each graph-ingest and graph-index entry; doing nothing fails boot with that instruction.

**D3. Unwatched outputs.** (a, recommended) Accept one warning-level `optional_index_unwatched` finding per declared
bucket no component declares it reads: six more on a full stack, beside graph-index's four today. (b) Drop that
finding for `kv-write` outputs: quieter, but a change to the composition check, outside this ruling.

Port names: the existing ones stay (`entity_states`, `outgoing_index`, `incoming_index`, `alias_index`,
`predicate_index`); new ones are the bucket name in lower case (`name_index`, `graph_index_records`,
`graph_ingest_applied_seq`, `community_index`, `embedding_index`, `embedding_dedup`). The list is built in code in each
package beside the `EnsureCatalogBucket` calls, so the declared set and the opened set are read side by side.

Proving tests: per owner, `DeclarePorts` with the default configuration and with a configuration whose `ports` holds
only inputs returns exactly its listed buckets as `kv-write` outputs, and `OutputPorts` matches; per owner, a
configuration with `ports.outputs` is refused naming the remedy; one composition test analyzes two graph-clustering
declarations and gets an error-severity finding naming `COMMUNITY_INDEX`, and a graph-ingest, graph-index,
graph-clustering, graph-embedding and graph-lexical stack gets no error. Examples suffice: the inputs do not interact,
each owner has one fixed set.

## Risks / Trade-offs

- A consumer configuration that lists graph-ingest's or graph-index's outputs stops booting (D2); the error names the
  fix. `docs/admission-ledger.yaml` and each package's README and `MIGRATION.md`, where one exists, say so.
- A reader of the declared set can drift from the opened set if a later change adds an `EnsureCatalogBucket` call
  without a port; review holds it, as the catalog's ownership is held today (`kvcatalog.go:31-34`).

## Migration Plan

Merge before PR #881 (#874), which edits the same configuration files; it merges `main` after. No state migration.

## Open Questions

None beyond D1 to D3, each with its recommendation.
