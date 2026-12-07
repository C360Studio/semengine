# Tasks: fix-840-graph-query-not-enabled

One PR. Gates per code task: `task verify` on a clean tree. Tests first, each seen to fail before the code.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:70161618894f`:
  <https://github.com/C360Studio/semengine/pull/895#issuecomment-7482561293>

## 1. The switches

- [x] 1.1 Tests first: `TestConfigEnableKeys` (replacing `TestConfigEmbeddingEnabled`) reads `embedding_enabled`,
  `spatial_enabled` and `temporal_enabled` each as false when left out or `null`, as written when a boolean, and refuses
  `"false"` and `0`; `TestDerivedIndexVerbsRefuseWhenNotEnabled` (replacing `TestEmbeddingVerbsRefuseWhenNotEnabled`)
  refuses `semantic`, `similar`, `spatial` and `temporal` invalid `not_enabled`, naming the verb and its key, one input
  and no error each, while their key is false, and forwards each when it is true. Premises:
  `processor/graph-query/config_test.go:113-138`, `processor/graph-query/lifecycle_test.go:157-221`. Check: each new
  case seen to fail against the base, then passes.
- [x] 1.2 Integration test first: `TestNotEnabledRefusesBeforeForwarding` gains `spatial` and `temporal` against a
  stand-in responder on each verb's subject that answers every request, so a forward would be answered: with the keys
  false both are refused `not_enabled`. With them true the stand-in's reply bytes come back: `tierOneConfig` sets all
  three keys, so `TestForwardPassesBytesBothWays` drives every forward. Premise:
  `processor/graph-query/embedding_integration_test.go:119-175`. Check: seen to fail against the base, then passes.
- [x] 1.3 `Config` gains `SpatialEnabled` and `TemporalEnabled`; `queryHandlers` picks each forward's key by its
  responder and `notEnabled` names the verb and key. Premises: `processor/graph-query/config.go:29-33`,
  `processor/graph-query/query.go:28-50,156-166`. Check: `task verify`.

## 2. Docs, review, archive

- [x] 2.1 `doc.go`, `README.md` (forward table, configuration table), `MIGRATION.md` (the `spatial` and `temporal`
  rows, the configuration steps) and the graph-query contract in `docs/admission-ledger.yaml` state the two keys and
  the refusal; so do `graph/README.md`, `docs/repository-map.md` and the `query-pattern` skill, which repeated the
  transient refusal. Premises: `processor/graph-query/doc.go:32-37`, `README.md:37-47,396-404`, `MIGRATION.md:148-150,211-212`,
  `docs/admission-ledger.yaml:4524-4528`. Check: `task docs:check`; `task verify`.
- [x] 2.2 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `a0b83cfb` by codex (gpt-6-astra, high): <https://github.com/C360Studio/semengine/pull/895#issuecomment-7486775780>
- [x] 2.3 Archive: `openspec archive fix-840-graph-query-not-enabled` and spec sync in one documents-only commit.
  Check: `task spec:check`.
