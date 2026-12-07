# Proposal: fix-840-graph-query-not-enabled

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:70161618894f

Track: `quick` (changes existing requirements of one capability, `graph-query`; one is renamed, none is added).
Closes #840. Milestone `v0.1.0-alpha.14`.

## Why

graph-query forwards `spatial` and `temporal` to `graph.spatial.query.bounds` and `graph.temporal.query.range`, which
nothing in this tree serves yet. Every request comes back transient `internal`: "try again". A caller using
`RequestWithRetryClassified` spends its whole retry budget on a request that cannot succeed, and each attempt adds an
error to graph-query's `Health`. `semantic` and `similar` already do the right thing when graph-embedding is not run:
the `embedding_enabled` key, false when left out, refuses them invalid `not_enabled`, naming the verb, before anything
is sent, and the refusal counts as an input, not an error.

## What changes

- graph-query gains two configuration keys, `spatial_enabled` and `temporal_enabled`, each false when left out or
  `null`, refused when not a boolean, like `embedding_enabled`.
- While a key is false, its verb (`spatial` or `temporal`) refuses every request invalid `not_enabled`, the message
  naming the verb and the key, without sending anything; one input, no error. Set true, the verb forwards as today.
- `semantic` and `similar` behave as today; their refusal message now names its key too.
- The package doc, README, `MIGRATION.md`, the admission-ledger contract and the `graph-query` spec say so.

What an operator sees change: `spatial` and `temporal` answer `not_enabled` instead of transient `internal` unless the
configuration sets their key true. No subject, reply shape or stored format changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- Each index gets its own switch, `spatial_enabled` and `temporal_enabled`, rather than one switch for both: the
  spatial index is ported in this milestone and the temporal index in the next, and a composition may run either one
  alone.
- Both switches are off unless the configuration turns them on, as the embedding switch is. Whether a switch turns on
  by itself once its index is ported is left to that port (#869, #870), not decided here.
- Turning a switch on while its index is not running still answers transient `internal`, naming the subject, as the
  embedding verbs do today: the switch says what the operator runs; graph-query does not probe for it.

## Impact

`processor/graph-query` (`config.go`, `query.go`, `doc.go`, `README.md`, `MIGRATION.md`, tests),
`docs/admission-ledger.yaml` (graph-query contract) and the `graph-query` spec. About 20 production lines. No `go.mod`
change. Merge order: no open pull request touches these files.

Not in scope: porting either index (#869, #870); `globalSearch`'s `time_range` and `area` hints, which stay reported
as not honoured.
