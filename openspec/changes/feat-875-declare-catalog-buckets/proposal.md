# Proposal: feat-875-declare-catalog-buckets

Approved-by:

Track: `design` (adds two `component-registration` Requirements). Closes #875. Milestone `v0.1.0-alpha.13`.

## Why

The tree holds two opposite answers to one question: how a component declares the framework buckets it writes.
graph-index makes the operator's configuration list four of its six buckets; graph-ingest makes it list
`ENTITY_STATES`; graph-clustering and graph-embedding refuse any listed output. The composition check that runs at
boot refuses a bucket two components declare they write, but it can only refuse what is declared, so two
graph-clustering instances, or a second writer of `NAME_INDEX`, boot unflagged today. The owner ruled on #875
(2026-12-06, option C, every bucket): a component declares every catalog bucket it writes itself, in code, through
`DeclarePorts`, whatever its configuration says; an operator does not list them.

## What changes

Each owner's `DeclarePorts`, and so its `OutputPorts`, returns a `kv-write` output for each catalog bucket it writes:
graph-ingest `ENTITY_STATES` and `GRAPH_INGEST_APPLIED_SEQ`; graph-index its four indexes, `NAME_INDEX` and
`GRAPH_INDEX_RECORDS`; graph-clustering `COMMUNITY_INDEX`; graph-embedding `EMBEDDING_INDEX` and `EMBEDDING_DEDUP`.
Every one of the four refuses a configuration that has `ports.outputs`, naming the fix, as graph-clustering and
graph-embedding already do. Two Requirements in `component-registration` state the rule; the package READMEs,
`config/example_config.json`, the catalog's comment and the admission ledger say the same.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- Two shared buckets stay undeclared: the readiness bucket every follower writes under its own key, and the rule
  state bucket every rule pack writes under its own keys. The boot check refuses any bucket two components declare,
  so declaring either would refuse every stack with two indexers or two rule packs (D1).
- A graph-index or graph-ingest configuration that still lists its buckets as outputs stops booting with an error that
  says to delete the block, rather than being accepted and ignored. Consumers whose configurations list them edit
  those files once; who they are was not measured (D2).
- A full stack's boot log gains one warning-level finding for each newly declared bucket nothing declares it reads,
  six in all, as graph-index's four already produce today, rather than this change also silencing that finding (D3).

## Impact

`processor/graph-ingest`, `processor/graph-index`, `processor/graph-clustering`, `processor/graph-embedding` (config
validation, `DeclarePorts`, tests, README and `MIGRATION.md` where one exists), `graph/kvcatalog` (a comment),
`config/example_config.json`, `component/README.md`, `docs/admission-ledger.yaml`. About 100 production lines and
250 test lines. No stored-format change, no `go.mod` change.

Not in scope: whether a component that reads another's bucket directly (graph-query reads `COMMUNITY_INDEX`) declares
that input (not ruled); the spatial and temporal owners (#869, #870), which follow this rule when they land; the
composition check itself. Merge order: no open pull request touches these files.
