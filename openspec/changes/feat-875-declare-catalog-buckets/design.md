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
- Buckets several components write by design: `GRAPH_STATUS` takes a readiness entry from graph-ingest
  (`processor/graph-ingest/readiness.go:394`) and from every follower: graph-index, graph-embedding,
  graph-clustering, graph-lexical and the rule processor's entity input; its catalog row names four of the six
  (`graph/kvcatalog/kvcatalog.go:87`). `RULE_STATE` is written by every rule processor: one per pack, and replicas
  of one pack share its pack ID and so its keys (`processor/rule/config.go:23-24`, `state_tracker.go:144-156`).
- `COMMUNITY_SUMMARIES` is catalogued to graph-clustering (`kvcatalog.go:188`) but nothing writes it, so it stays
  undeclared.

## Goals / Non-Goals

Goals: every catalog bucket a component alone writes is a `kv-write` output its `DeclarePorts` returns whatever the
configuration says; no configuration lists one; the composition check refuses a second writer, two instances of one
component included. Non-goals: input declarations for direct bucket reads (not ruled); changing the composition check.

## Decisions

**D1. Buckets several components write.** The owner chose (a) on #875 (clarification of 2026-12-06): "Every catalog
bucket a component alone writes is declared. `GRAPH_STATUS` and `RULE_STATE` are not, because several components
write each by design. No other bucket is exempt, and "internal" is not a reason." (b), declaring them too, would refuse
every stack with two followers or two rule processors, and would need a key scope on `KVWritePort`, overlap logic in
the check and a shared mark in the catalog to undo that. Adopter seam: a new owner (#869, #870) declares the buckets
it alone writes and nothing for readiness; doing nothing leaves its buckets invisible to the check, as
graph-clustering's are today. What D1 leaves open: graph-lexical writes no bucket alone, so two instances of it still
pass the check; #885 fixes that by declaring its query verb.

**D2. A configuration that still lists the buckets.** (a, recommended) graph-index and graph-ingest refuse any
`ports.outputs`, naming the fix ("graph-index declares its buckets itself; remove ports.outputs"), as graph-clustering
and graph-embedding already do: one rule in four owners, and a stale file fails at boot, loudly, once. (b) Accept a
list naming only the component's own buckets and ignore it: no file breaks, but a key with one legal value and no
effect stays, the cost option C was chosen to remove. Who lists them outside this repository was not measured (sister
repositories were not read); in it, `config/example_config.json` and tests do. Adopter seam: delete the `outputs`
block of each graph-ingest and graph-index entry; doing nothing fails boot with that instruction. No spelling of a
`ports` block boots on both versions: today one must list the outputs (`processor/graph-ingest/config.go:34-36`,
`processor/graph-index/config.go:59-98`), afterwards it must not; a configuration with no `ports` block takes the
defaults on both. The migration notes say so.

**D3. Unwatched outputs.** (a, recommended) Accept one warning-level `optional_index_unwatched` finding per declared
bucket no component declares it reads: six more on a full stack, beside graph-index's four today. (b) Drop that
finding for `kv-write` outputs: quieter, but a change to the composition check, outside this ruling; filed as #886.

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

Merge order #879 -> #880 (#873) -> #881 (#874); #881 edits the same configuration files and merges `main` after this.
No state migration.

## Open Questions

None. D1 is the owner's clarification; D2 and D3 carry their recommendations.
