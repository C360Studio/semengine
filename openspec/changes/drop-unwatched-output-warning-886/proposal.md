# Proposal: drop-unwatched-output-warning-886

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:19b15f32e30c

Track: `quick`: changes one existing requirement of one capability (`composition-validation`) and adds none.
Closes #886. Milestone `v0.1.0-alpha.18`.

## Why

A `kv-write` output says which bucket a component writes. When no component in the composition declares that it watches
or reads that bucket, the composition check reports an `orphaned_port` warning, `optional_index_unwatched`
(`internal/flowgraph/flowgraph.go:826-828`), and the component manager logs it at Warn on every boot.

Measured at `44db6b69`, with one each of graph-ingest, graph-index, graph-clustering, graph-embedding, graph-lexical,
graph-index-spatial and graph-index-temporal on default settings: 14 warnings, 10 of them this one. They name six
buckets of graph-index, two of graph-embedding, one of graph-clustering and one of graph-ingest. An operator can act
on none: these buckets are read through query verbs, which no port declares as a read of the bucket. They bury the
warnings that matter.

## What changes

- A `kv-write` output that nothing watches or reads gives no finding, at boot and in `composition.Validate` alike.
- The constant `optional_index_unwatched` and the suggestion text that goes with it are removed. Both are used only for
  this case: a `kv-watch` port can only be an input (`component/port_codec.go:65`).
- Unchanged: two writers of one bucket are still a `connection_pattern_error`, which refuses boot; a `kv-watch` or
  `kv-read` input whose bucket nothing writes is still an `orphaned_port` warning; a component with no connection at all
  is still a `disconnected_node` warning; an unused request port still gives `optional_api_unused`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The warning goes for every `kv-write` output, a product's own components included.** Recommended: the check cannot
  tell a bucket read through requests from one nobody reads, and a misspelled bucket name still shows on the reader's
  side, as an input nothing writes. The cost: a bucket that truly has no reader is no longer pointed out. Other option:
  drop it only for the framework's own buckets, which keeps the warning for products but needs the check to know the
  bucket catalog.

## Who was checked

No specification, guide or decision record on `main` names `optional_index_unwatched`; two archived changes do, as
history. Searched through GitHub on 2026-12-16, at each `main`: semsource `06e539d0`, semteams `6d329c7f` and semboids
`b152b66d` name it only in saved logs, recorded baselines and archived documents; semconnect `d0d06e00`, semmachina
`4812ac1d` and bbops `dd29fcf2` do not name it. No code branches on it. semteams' recorded baseline expects one such
warning (`teams-loop`, port `trajectories`), which will be gone when it next takes a release.

## Impact

`internal/flowgraph` (`flowgraph.go`, `doc.go`, `README.md` and tests), `composition/analyze.go` and tests, the
`composition-validation` spec and the `internal/flowgraph` row of `docs/admission-ledger.yaml`. No exported signature
of a public package changes and no configuration stops working. No gate file changes.

PR #1027 (#911) merges first. Both edit `composition/analyze.go`, `docs/admission-ledger.yaml` and the
`composition-validation` spec, in different functions, rows and requirements. This branch merges `main` after it lands
and before the review.
