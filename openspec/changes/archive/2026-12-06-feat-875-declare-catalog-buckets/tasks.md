# Tasks: feat-875-declare-catalog-buckets

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The proposal and design are approved: judged by codex (gpt-6-astra, high) at `sha256:2c95f0f0e385`
  (PR #879 comment 7466031626).

## 1. Owners declare their buckets

- [x] 1.1 Tests first, each seen to fail: per owner, `TestDeclarePortsOwnedBuckets` (default configuration, and
  `ports` with inputs only: exactly the listed `kv-write` outputs; `OutputPorts` of the built component matches) and
  `TestConfigRefusesOutputs` (any `ports.outputs` refused naming the remedy, through `DeclarePorts` and the factory);
  existing config tests that build outputs are rewritten to the new rule. Premises:
  `processor/graph-index/config.go:59-104`, `processor/graph-ingest/config.go:33-60`,
  `processor/graph-clustering/config.go:67-73`, `processor/graph-embedding/config.go:54-59`. Check: each new case
  fails against the base, then passes.
- [x] 1.2 Each owner builds its `kv-write` outputs in code beside its `EnsureCatalogBucket` calls and returns them from
  `resolveConfig`; graph-index and graph-ingest refuse `ports.outputs` and drop outputs from `DefaultConfig`;
  graph-clustering's and graph-embedding's refusal text names the buckets they declare. Premises:
  `processor/graph-index/component.go:97-150`, `processor/graph-index/index.go:52-81`,
  `processor/graph-ingest/component.go:205-240,619,648`, `processor/graph-clustering/component.go:72-100,209`,
  `processor/graph-embedding/component.go:114-160,442,446`. Check: 1.1 passes; `task verify`.
- [x] 1.3 `TestOwnedBucketWriters` in `composition`: two graph-clustering declarations give an error-severity finding
  naming `COMMUNITY_INDEX`; one each of graph-ingest, graph-index, graph-clustering, graph-embedding and graph-lexical
  gives no error-severity finding. Premises: `composition/analyze.go:62-75`, `internal/flowgraph/flowgraph.go:631-637`.
  Check: the first case fails against the base; `task verify`.

## 2. Docs, review, archive

- [x] 2.1 The four packages' READMEs and `MIGRATION.md` where one exists (stating that no spelling of a `ports` block
  boots on both versions, and that no `ports` block takes the defaults on both), `config/example_config.json`,
  `component/README.md`, the catalog comment at `graph/kvcatalog/kvcatalog.go:167-168`, and the admission ledger's
  four component contracts describe the rule; the `GRAPH_STATUS` owner text at `graph/kvcatalog/kvcatalog.go:87`
  names its six writers (graph-clustering and graph-lexical added); a rule row ("every catalog bucket a component
  alone writes is a `kv-write` output its `DeclarePorts` returns; `GRAPH_STATUS` and `RULE_STATE` are not";
  `review`; `component-registration` spec) is added to `AGENTS.md` § 1 and `.agents/rules-index.md`. Check:
  `task docs:check`; `task ateam:doctor` (row parity); `task verify`.
- [x] 2.2 Another agent's review approves the head; its record is on the PR. Check: the record's URL:
  <https://github.com/C360Studio/semengine/pull/879#issuecomment-7466772269> (codex gpt-6-astra high, APPROVE at
  `a1cff0c7`); its MEDIUM finding (`component/README.md` did not state the rule) is fixed in the README.
- [x] 2.3 Archive: `openspec archive feat-875-declare-catalog-buckets`, specs synced, in one documents-only commit.
  Check: `task spec:check`.
