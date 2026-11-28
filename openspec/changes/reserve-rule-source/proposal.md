# Proposal: reserve-rule-source

Approved-by: cglusky (2026-11-28) <https://github.com/C360Studio/semengine/pull/784#issuecomment-7242485990> sha256:975bade56bc4

Track: `quick`. Closes #783.

## Why

The rule processor writes its statements under the source `rule_engine`. Its remove and update actions rely on that
source to tell a rule's statements from every other writer's: a remove clears only `rule_engine` statements, and fails
when only another writer's are present. Today any producer on the stream lane may also write under `rule_engine`,
because `graph/sources.go` does not reserve it. A rule's remove or update would then clear or replace that producer's
value as if a rule had written it. Nothing fires a rule yet, so nothing is affected now. The owner ruled that the fix
lands before rules fire (#783), and asked for it now.

## What changes

- `graph/sources.go` gains `SourceRule = "rule_engine"`, and `IsReservedSource` reports it. The rule processor's
  writer uses that constant instead of its own.
- The stream lane refuses a message carrying a statement under `rule_engine`, as it already refuses the other reserved
  sources. Its refusal text names the rule processor among the reserved writers.
- The mutation lane still accepts it, so the rule processor's writes are unchanged.

## Decisions you are making by approving

- **`rule_engine` becomes a reserved source (owner ruling on #783).** A product that wrote under that name on the
  stream lane would now have its message refused as poison. No product does today.

## Impact

`graph/sources.go`, `processor/rule/triple_writer.go`, graph-ingest's refusal text and tests, the `graph-entity-writes`
spec, and the ledger rows for `graph` and `processor/rule` if they list the reserved sources.
