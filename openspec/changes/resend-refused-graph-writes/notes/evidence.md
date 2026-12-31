# Evidence

Run on 2026-12-31 on a 12-core Mac, Go 1.27.5, nats-server from the repository's pinned image, at `1eae65de` plus the
tests of task 1.1. The prototype is the design's change, applied only at build time (`go test -overlay`); it is in no
commit. The probe files are local to that machine; their results are copied here.

## The two cases

`go test -tags integration -run <test> ./processor/rule/`

| Test | Unchanged code | With the prototype |
| --- | --- | --- |
| `TestGraphIngestRestartedAloneLosesNoWrite`, `add_triple` | fails 2 of 2: 8 of 20 without the statement each time | passes 7 of 7 |
| the same, `update_triple` | fails 2 of 2: 5 and 8 of 20 | passes 7 of 7 |
| `TestFirstGraphWriterAppliedLiveKeepsItsWrite` | fails 5 of 5: no statement | passes 7 of 7 |

Each test also checks that the `publish` before the write in the same list ran once for each entity.

## Under load

A probe: 3,000 inputs are published while a pack with a `publish` and one graph write runs. graph-ingest is stopped with
about 1,100 of them stored, and started again. Entities without the statement at the end, two runs of each:

| Action | Unchanged code | With the prototype |
| --- | --- | --- |
| `add_triple` | 774 and 793 of 3,000 | 0 and 0 |
| `update_triple` | 769 and 803 of 3,000 | 0 and 0 |

On the unchanged code 1,563 of the 3,139 failures were "no responders" for a mutation, 25 were "component not started",
and the other 1,551 were `update_triple` failures that were not split by cause. No action failed with the prototype.

## What "nothing was done" may match

A first prototype sent again after any transient refusal with no code. A product's lifecycle manager, and the
manager's own "retries exhausted", return such errors as well, so the package's tests that make a lookup fail waited
15 s each. All integration tests of `processor/rule` passed, in 311 s. With the refusal marked where the reply is read
(D2) they pass in 217 s; PR #1209 measured 217 to 223 s before this change.

## Not run

- graph-ingest killed with a request in flight, or hung: by reading, that request times out and is commit-unknown.
- graph-ingest as a separate process: the tests stop and start it in the test process, on the rules' own connection.
- The lifecycle lookup of a rule's conditions, reconcile and workflow actions during an outage: by reading only, until
  the tests of task 1.3.
