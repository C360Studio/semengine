# Tasks: drop-unwatched-output-warning-886

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Tests first. In `composition/owned_buckets_test.go`: the stack with one of each bucket owner, graph-lexical,
  graph-index-spatial and graph-index-temporal raises no `orphaned_port` finding on an output, and still raises the
  ones on its unconnected inputs; one component whose only port is a `kv-write` output raises `disconnected_node` and
  nothing else; a `kv-watch` and a `kv-read` input on a bucket nothing writes each raise an `orphaned_port` warning
  beside a `kv-write` output to another bucket. The two-writer refusal of the same file stays as it is. Check: the
  first two fail without the change.
- [ ] 1.2 `findOrphanedPorts` skips a `kv-write` output; `IssueOptionalIndexUnwatched` and its suggestion in
  `composition/analyze.go` go; the subtest in `internal/flowgraph/flowgraph_validation_test.go` that tolerates either
  answer asserts that there is no orphan. Check: the tests of 1.1 pass; `task mutate:check` detects the skip removed.
- [ ] 1.3 `internal/flowgraph/doc.go`, `internal/flowgraph/README.md` and the `internal/flowgraph` row of
  `docs/admission-ledger.yaml` say that a `kv-write` output is never an orphan. Check: `task docs:check`.
- [ ] 1.4 Merge `main` once PR #1027 has landed. Check: `task verify` on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive drop-unwatched-output-warning-886` in one commit that touches only `openspec/`.
  Check: `task spec:check`.
