# Tasks: drop-unwatched-output-warning-886

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:19b15f32e30c`:
  <https://github.com/C360Studio/semengine/pull/1029#issuecomment-7774374186>

## 1. The change

- [x] 1.1 Tests first. In `composition/owned_buckets_test.go`: the stack with one of each bucket owner, graph-lexical,
  graph-index-spatial and graph-index-temporal raises no `orphaned_port` finding on an output, and still raises the
  ones on its unconnected inputs; one component whose only port is a `kv-write` output raises `disconnected_node` and
  nothing else; a `kv-watch` and a `kv-read` input on a bucket nothing writes each raise an `orphaned_port` warning
  beside a `kv-write` output to another bucket. The two-writer refusal of the same file stays as it is. Check: the
  first two fail without the change.
  Evidence: before the change `TestOwnedBucketWriters/one_of_each`, `TestUnreadBucketOutput` and the flowgraph subtest
  failed, each naming the bucket outputs. Correction to `proposal.md`: that stack gives 15 warnings, not 14; 10 are this
  one and the 5 that stay are on unconnected inputs. The proposal is left as approved, since an edit would end its
  approval.
- [x] 1.2 `findOrphanedPorts` skips a `kv-write` output; `IssueOptionalIndexUnwatched` and its suggestion in
  `composition/analyze.go` go; the subtest in `internal/flowgraph/flowgraph_validation_test.go` that tolerates either
  answer asserts that there is no orphan. Check: the tests of 1.1 pass; `task mutate:check` detects the skip removed.
  Evidence: the tests pass; `task mutate:check` reports detection with the skip removed for each of the three tests.
- [x] 1.3 `internal/flowgraph/doc.go`, `internal/flowgraph/README.md` and the `internal/flowgraph` row of
  `docs/admission-ledger.yaml` say that a `kv-write` output is never an orphan. Check: `task docs:check`.
- [x] 1.4 Merge `main` once PR #1027 has landed. Check: `task verify` on a clean tree.
  Evidence: merged `fbfb307f` with no conflict; `task verify` passed at the merge commit `96db4ecd`. The requirement this
  change modifies reads the same on `main`, so the delta stands; the seventeenth finding type touches two others.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  APPROVE at `256b5814` by codex (gpt-6.3-astra, high):
  <https://github.com/C360Studio/semengine/pull/1029#issuecomment-7777717150>
- [x] 2.2 Archive: `openspec archive drop-unwatched-output-warning-886` in one commit that touches only `openspec/`.
  Check: `task spec:check`.
