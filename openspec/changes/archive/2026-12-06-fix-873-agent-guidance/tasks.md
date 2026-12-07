# Tasks: fix-873-agent-guidance

Gates per task: `task docs:check` for Markdown; `task verify` on a clean tree for a task that edits Go, a contract or
`AGENTS.md`. Every line number is re-read against the tree before it is edited.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 2. Rules and contracts

- [x] 2.1 Items 1 and 2 in `AGENTS.md` and `.agents/rules-index.md`: reword the payload row to the three cases and add
  the mutation protocol to the entity-writes row, row for row, `AGENTS.md` under 24,000 bytes. Check:
  `task ateam:doctor`.
- [x] 2.2 Items 1 to 4 in the developer and reviewer contracts: the payload cases, the mutation protocol, a link to
  `component/README.md` § New component in place of the two graph-ingest examples, and the shared-helper table.
  Check: `task verify`.

## 3. Skills

- [x] 3.1 `new-payload`: the three cases (item 1); a worked example that is published, in place of
  `inference.ContainerEntity`; `storage/objectstore` among the registering packages (item 8). Check: `task docs:check`.
- [x] 3.2 `entity-or-bucket`: a "How to write an entity" section (item 2). `query-pattern`: item 9. `kv-or-stream`:
  item 10. Check: `task docs:check`.

## 4. Package pages and code

- [x] 4.1 `message/README.md` cut to the codec contract (item 5); `component/README.md` § New component (items 3
  and 6), following #875's ruling on declaring written catalog buckets; `graph/README.md` (item 7). Check:
  `task docs:check`.
- [x] 4.2 Item 11: `docs/boot.md` names `lifecycle.RegisterPayloads`; the refusal in
  `processor/graph-ingest/canonical_mutations.go` names the call to make, with a test that reads the new text and
  was seen to fail first. Check: `task verify`.
- [x] 4.3 Doc comments of items 7 and 12: `graph/graphable.go`, `pkg/lifecycle/harness_entity.go`,
  `message/rule_readable.go`, `internal/harness/payloadfixture/testing.go`, `gateway/graph-gateway/component.go`.
  Check: `task verify`.

## 4a. Review round 1

- [x] 4a.1 Separate wire shape from registration: the `new-payload` skill's "When a type is registered" names an
  entity's message type as a second reason to register (`HarnessMessageType`, `graph.hierarchy_container.v1`), and
  the `AGENTS.md` and `rules-index.md` rows, both contracts and `message/README.md` say the same. Check:
  `task verify`.

## 5. Land

- [x] 5.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
