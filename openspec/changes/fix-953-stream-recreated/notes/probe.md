# Notes: the probe for #953

## What CI shows

Run 48795689823, job `Integration`, graph-ingest under `-shuffle 1796997421481533960` on a 4-core runner (load 0.97
when `task verify` started). The failing test ran 0.10 s; the log shows each test's graph-ingest starting about 50 ms
after the last one stopped, so the reset's deletion of `ENTITY` and this test's own deletion were well under a second
apart. The assertion that failed (line 144) passed at line 138, before the restart, so the old record was still
refused; after the restart a record of the new generation existed.

## Why only the new stream's messages explain line 144

`appliedSequenceReached` (`processor/graph-ingest/applied_sequence.go:122-124`) is true only when the record's
generation equals the stream's current creation time. The old record holds the deleted stream's creation time, which
line 132 checks differs from the new one. A record of the new generation is written only by a graph-ingest consuming
from the new stream (`consume.go:80-92`), and the test published nothing to it before line 144.

## Probe

A copy of the test (local only, removed) on the package's shared server, three variants. `plant` makes a non-empty
`/tmp/nats/jetstream/$G/streams/.ENTITY` in the container before the delete; `purge` purges `ENTITY` first.

```text
--- PASS: TestIntegration_Probe953_Plain
    recreated: msgs=0 first=0 last=0
--- FAIL: TestIntegration_Probe953_Planted
    recreated: msgs=2 first=1 last=2
    Error: Should be false
    Messages: the old record must not answer reached after a restart alone
--- FAIL: TestIntegration_Probe953_PlantedPurged
    recreated: msgs=0 first=3 last=2
    Error: "3" is not less than "2"
    Messages: the recreated stream must restart its sequences
```

The streams directory just after the reset, on this Mac, held only `ENTITY`: the earlier deletion's directory was
already gone, which is why the collision needs a slower host. Server source read at `nats-server/v2@v2.15.0` and
`v2.15.3`: `fileStore.Delete` is identical in both (it returns the failed `os.Rename`; `stream.go` ignores the error),
so PR #952's image move does not change it. The image the probe ran is the repository's pin (2.15.0).

## Natural reproduction, not achieved

- `go test -tags integration -count=300 -failfast -run 'TestIntegration_AppliedSequence_StreamRecreated$'
  ./processor/graph-ingest/`: `ok` (32.2 s).
- The same at `-count=400` with a container (`semengine-stress-953`, removed) burning 12 CPUs and writing 200 MB with
  `fsync` in a loop in the Docker VM: `ok` (74.3 s).
- `go test -race -tags integration -count=1 -shuffle=1796997421481533960 ./processor/graph-ingest/` three times: `ok`
  each time (48-50 s).

## After the fix (task 1.1, at 8129acee)

The test runs on its own server. A `go test -overlay` copy of the changed test file that lists the streams directory
and plants a non-empty `.ENTITY` directory just before the delete (local only):

```text
== original
ok   github.com/c360studio/semengine/processor/graph-ingest  1.764s
== planted copy
    applied_sequence_integration_test.go:147: streams before delete: "ENTITY\nKV_ENTITY_STATES\nKV_GRAPH_INGEST_APPLIED_SEQ\nKV_GRAPH_STATUS\n"
    applied_sequence_integration_test.go:156:
        Error:     Should be zero, but was 2
        Messages:  the recreated stream must hold none of the deleted stream's messages
--- FAIL: TestIntegration_AppliedSequence_StreamRecreated (0.39s)
== original
ok   github.com/c360studio/semengine/processor/graph-ingest  1.777s
```

Line 156 of the copy is line 145 of the real file (the copy adds three imports and eight lines). On the own server
the streams directory holds no dot-prefixed entry before the delete: no earlier deletion of `ENTITY` exists there.
`go test -race -tags integration -count=30 -run 'TestIntegration_AppliedSequence_StreamRecreated$'
./processor/graph-ingest/`: `ok` (14.3 s).
