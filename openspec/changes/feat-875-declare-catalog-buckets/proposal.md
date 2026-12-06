# Proposal: feat-875-declare-catalog-buckets

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:2c95f0f0e385

Track: `design` (adds two `component-registration` Requirements). Closes #875. Milestone `v0.1.0-alpha.13`.

## Why

The tree holds two opposite answers to one question: how a component declares the framework buckets it writes.
graph-index makes the operator's configuration list four of its six buckets; graph-ingest makes it list
`ENTITY_STATES`; graph-clustering and graph-embedding refuse any listed output. The composition check that runs at
boot refuses a bucket two components declare they write, but it can only refuse what is declared, so two
graph-clustering instances, or a second writer of `NAME_INDEX`, boot unflagged today. The owner ruled on #875
(2026-12-06, option C, every bucket): a component declares every catalog bucket it writes itself, in code, through
`DeclarePorts`, whatever its configuration says; an operator does not list them. The owner's clarification of
D1: "Every catalog bucket a component alone writes is declared. `GRAPH_STATUS` and `RULE_STATE` are not, because
several components write each by design. No other bucket is exempt, and "internal" is not a reason."

## What changes

Each owner's `DeclarePorts`, and so its `OutputPorts`, returns a `kv-write` output for each catalog bucket it alone writes:
graph-ingest `ENTITY_STATES` and `GRAPH_INGEST_APPLIED_SEQ`; graph-index its four indexes, `NAME_INDEX` and
`GRAPH_INDEX_RECORDS`; graph-clustering `COMMUNITY_INDEX`; graph-embedding `EMBEDDING_INDEX` and `EMBEDDING_DEDUP`.
Every one of the four refuses a configuration that has `ports.outputs`, naming the fix, as graph-clustering and
graph-embedding already do. `COMMUNITY_SUMMARIES`, catalogued to graph-clustering, stays undeclared: nothing writes
it. Two Requirements in `component-registration` state the rule; a row in `AGENTS.md` and `.agents/rules-index.md`
names it for the spatial and temporal owners; the package READMEs, `config/example_config.json`, the catalog (its
comment and the `GRAPH_STATUS` row, which names four of its six writers) and the admission ledger say the same.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- Two buckets that several components write by design stay undeclared: the readiness bucket every indexer writes,
  and the rule state bucket every rule processor writes. The boot check refuses any bucket two components declare,
  so declaring either would refuse every stack with two indexers or two rule processors (D1, as the owner clarified).
- A graph-index or graph-ingest configuration that still lists its buckets as outputs stops booting with an error that
  says to delete the block, rather than being accepted and ignored. Consumers whose configurations list them edit
  those files once, and no spelling of a ports block boots on both versions; who they are was not measured (D2).
- A full stack's boot log gains one warning-level finding for each newly declared bucket nothing declares it reads,
  six in all, as graph-index's four already produce today, rather than this change also silencing that finding (D3).

## Impact

`processor/graph-ingest`, `processor/graph-index`, `processor/graph-clustering`, `processor/graph-embedding` (config
validation, `DeclarePorts`, tests, README and `MIGRATION.md` where one exists), `graph/kvcatalog` (a comment and the
`GRAPH_STATUS` row), `config/example_config.json`, `component/README.md`, `docs/admission-ledger.yaml`, `AGENTS.md`,
`.agents/rules-index.md`. About 100 production lines and 250 test lines. No stored-format change, no `go.mod` change.

Not in scope: whether a component that reads another's bucket directly (graph-query reads `COMMUNITY_INDEX`) declares
that input (not ruled); the spatial and temporal owners (#869, #870), which follow this rule when they land; the
composition check itself, whose follow-ups are filed: #885 (two graph-lexical instances pass unflagged) and #886 (the
unwatched-output warning). Merge order: #879 -> #880 (#873) -> #881 (#874); #881 edits the same configuration files
and merges `main` after this.
