# Tasks: reserve-rule-source

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 OPEN-Q: the owner fills `Approved-by:`.
  Hold: OPEN-Q proposal awaits owner approval.

## 2. Change

- [x] 2.1 Tests first, each seen to fail. `TestIsReservedSourceNamesAll` (`graph/write_rules_test.go`) names
  `rule_engine` as a literal. graph-ingest's stream-lane refusal test (`processor/graph-ingest/statement_metadata_test.go`)
  gains a statement under `rule_engine`, refused as poison and counted with `reason="reserved_source"`. A mutation-lane
  case shows a statement under `rule_engine` is not refused for its source; the rule writer's integration test
  (`processor/rule/triple_writer_integration_test.go`) already writes under it and must still pass.
- [x] 2.2 Add `SourceRule = "rule_engine"` to `graph/sources.go` and to `IsReservedSource`; update the block's comment
  to name the rule processor. `processor/rule/triple_writer.go` uses `graph.SourceRule` in place of `ruleSource`.
  graph-ingest's reserved-source refusal text names the rule processor. Any ledger row or doc that lists the reserved
  sources (`git grep -n 'semengine-lifecycle' -- docs '*.md'`) lists `rule_engine` too.

## 3. Land

- [ ] 3.1 Sync `openspec/specs/graph-entity-writes/` and archive the change as the PR's last content commit. Check:
  `task spec:check`.
