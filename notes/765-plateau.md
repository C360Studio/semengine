# Probe: the indexed revision during a warm restart, with and without `coalesce_ms` (#765)

Base: `main` at 3fbc6eb3. Test: `TestProbePlateau765` in `processor/graph-index/probe765_integration_test.go`; it uses
helpers from the #108 probe, copied beside it. Host: Apple M3 Pro, NATS in Docker Desktop (pinned image).

```bash
PROBE_108_SIZE=40000 go test -tags integration -count=1 -timeout 30m -run '^TestProbePlateau765$' -v ./processor/graph-index
```

- `warm`: stop and start over an unchanged store.
- `resent-during`: every entity written again with equal statements, directly to `ENTITY_STATES`, while the restart replays.
- `query_ready`: queries are answered. `reached_target`: the indexed revision reached the last write.
- The last column reads: after 50 % of the time to `reached_target`, the indexed revision had covered this share of the
  revisions the run had to cover.

## 40,000 entities, `main` unchanged

```text
RESULT cold-build           n=40000 workers=16 coalesce_ms=0 query_ready=110.35s reached_target=110.35s resent_in=0.00s listings=160000 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:12.3% 10%:21.6% 25%:43.8% 50%:67.5% 75%:85.2% 90%:94.0% 95%:96.8% 99%:99.0% 100%:100.0%
RESULT warm                 n=40000 workers=1 coalesce_ms=0 query_ready=14.45s reached_target=14.45s resent_in=0.00s listings=0 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:5.0% 10%:10.4% 25%:26.2% 50%:52.3% 75%:76.2% 90%:89.7% 95%:95.0% 99%:98.9% 100%:100.0%
RESULT warm                 n=40000 workers=1 coalesce_ms=200 query_ready=14.74s reached_target=14.74s resent_in=0.00s listings=0 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:0.0% 50%:0.0% 75%:0.0% 90%:0.1% 95%:0.1% 99%:0.1% 100%:100.0%
RESULT warm                 n=40000 workers=1 coalesce_ms=0 query_ready=14.33s reached_target=14.33s resent_in=0.00s listings=0 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:5.2% 10%:10.1% 25%:26.0% 50%:50.9% 75%:73.6% 90%:89.4% 95%:94.7% 99%:98.9% 100%:100.0%
RESULT warm                 n=40000 workers=1 coalesce_ms=200 query_ready=14.04s reached_target=14.04s resent_in=0.00s listings=0 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:0.0% 50%:0.0% 75%:0.0% 90%:0.0% 95%:0.0% 99%:0.1% 100%:100.0%
RESULT warm                 n=40000 workers=1 coalesce_ms=0 query_ready=13.51s reached_target=13.51s resent_in=0.00s listings=0 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:4.9% 10%:10.1% 25%:24.4% 50%:48.9% 75%:74.6% 90%:89.9% 95%:94.9% 99%:99.0% 100%:100.0%
RESULT warm                 n=40000 workers=1 coalesce_ms=200 query_ready=13.43s reached_target=13.43s resent_in=0.00s listings=0 record_gets=40000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:0.0% 50%:0.0% 75%:0.0% 90%:0.0% 95%:0.0% 99%:0.1% 100%:100.0%
RESULT resent-during        n=40000 workers=1 coalesce_ms=0 query_ready=13.62s reached_target=18.74s resent_in=0.95s listings=0 record_gets=55699 failed=0 | indexed share of the revisions, by share of the time: 5%:2.2% 10%:5.7% 25%:16.2% 50%:64.4% 75%:82.0% 90%:92.8% 95%:96.4% 99%:99.3% 100%:100.0%
RESULT resent-during        n=40000 workers=1 coalesce_ms=200 query_ready=14.75s reached_target=26.18s resent_in=1.14s listings=0 record_gets=73713 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:0.0% 50%:0.0% 75%:57.9% 90%:57.9% 95%:57.9% 99%:57.9% 100%:100.0%
RESULT resent-during        n=40000 workers=1 coalesce_ms=0 query_ready=15.86s reached_target=21.32s resent_in=1.06s listings=0 record_gets=55617 failed=0 | indexed share of the revisions, by share of the time: 5%:2.3% 10%:5.5% 25%:15.9% 50%:62.4% 75%:81.0% 90%:92.2% 95%:96.1% 99%:99.2% 100%:100.0%
RESULT resent-during        n=40000 workers=1 coalesce_ms=200 query_ready=15.35s reached_target=27.60s resent_in=1.20s listings=0 record_gets=73560 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:0.0% 50%:0.0% 75%:58.0% 90%:58.1% 95%:58.1% 99%:58.1% 100%:100.0%
RESULT resent-during        n=40000 workers=1 coalesce_ms=0 query_ready=16.36s reached_target=21.99s resent_in=1.06s listings=0 record_gets=55502 failed=0 | indexed share of the revisions, by share of the time: 5%:2.3% 10%:6.1% 25%:16.5% 50%:65.5% 75%:81.1% 90%:92.2% 95%:96.1% 99%:99.2% 100%:100.0%
RESULT resent-during        n=40000 workers=1 coalesce_ms=200 query_ready=16.19s reached_target=28.53s resent_in=1.42s listings=0 record_gets=75210 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:0.0% 50%:0.0% 75%:56.0% 90%:56.0% 95%:56.0% 99%:56.0% 100%:100.0%
ok  	github.com/c360studio/semengine/processor/graph-index	340.784s
```

## 2,000 entities, with the coalescer's batch sorted by revision (a local edit, not committed)

`slices.SortFunc(batch, ...)` by `Revision` at the end of `take` in `internal/revcoalesce/revcoalesce.go`.

```text
RESULT cold-build           n=2000 workers=16 coalesce_ms=0 query_ready=2.32s reached_target=2.32s resent_in=0.00s listings=8000 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:3.4% 10%:7.5% 25%:24.6% 50%:51.6% 75%:72.2% 90%:84.2% 95%:91.4% 99%:98.0% 100%:100.0%
RESULT warm                 n=2000 workers=1 coalesce_ms=0 query_ready=0.76s reached_target=0.76s resent_in=0.00s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:3.5% 10%:8.8% 25%:25.1% 50%:50.4% 75%:75.2% 90%:88.0% 95%:94.0% 99%:99.2% 100%:100.0%
RESULT warm                 n=2000 workers=1 coalesce_ms=200 query_ready=0.93s reached_target=0.93s resent_in=0.00s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:3.9% 50%:37.6% 75%:69.2% 90%:88.3% 95%:94.2% 99%:98.8% 100%:100.0%
RESULT warm                 n=2000 workers=1 coalesce_ms=0 query_ready=0.72s reached_target=0.72s resent_in=0.00s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:3.1% 10%:6.9% 25%:21.3% 50%:47.7% 75%:75.0% 90%:90.7% 95%:95.0% 99%:99.2% 100%:100.0%
RESULT warm                 n=2000 workers=1 coalesce_ms=200 query_ready=0.93s reached_target=0.93s resent_in=0.00s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:3.1% 50%:35.2% 75%:68.3% 90%:87.0% 95%:93.4% 99%:98.8% 100%:100.0%
RESULT warm                 n=2000 workers=1 coalesce_ms=0 query_ready=0.70s reached_target=0.69s resent_in=0.00s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:4.0% 10%:9.2% 25%:25.1% 50%:49.8% 75%:72.8% 90%:88.9% 95%:94.5% 99%:99.1% 100%:100.0%
RESULT warm                 n=2000 workers=1 coalesce_ms=200 query_ready=0.97s reached_target=0.97s resent_in=0.00s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:4.2% 50%:36.8% 75%:69.3% 90%:87.3% 95%:93.5% 99%:98.7% 100%:100.0%
RESULT resent-during        n=2000 workers=1 coalesce_ms=0 query_ready=0.76s reached_target=1.39s resent_in=0.07s listings=0 record_gets=4000 failed=0 | indexed share of the revisions, by share of the time: 5%:1.8% 10%:6.3% 25%:22.1% 50%:46.4% 75%:72.8% 90%:89.6% 95%:94.6% 99%:99.0% 100%:100.0%
RESULT resent-during        n=2000 workers=1 coalesce_ms=200 query_ready=0.94s reached_target=0.94s resent_in=0.05s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:2.1% 50%:17.2% 75%:34.0% 90%:43.1% 95%:45.6% 99%:48.1% 100%:100.0%
RESULT resent-during        n=2000 workers=1 coalesce_ms=0 query_ready=0.78s reached_target=1.45s resent_in=0.07s listings=0 record_gets=4000 failed=0 | indexed share of the revisions, by share of the time: 5%:1.8% 10%:6.5% 25%:21.7% 50%:46.7% 75%:72.8% 90%:89.5% 95%:94.3% 99%:99.0% 100%:100.0%
RESULT resent-during        n=2000 workers=1 coalesce_ms=200 query_ready=0.97s reached_target=0.97s resent_in=0.06s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:1.8% 50%:17.5% 75%:32.2% 90%:41.4% 95%:44.6% 99%:48.0% 100%:100.0%
RESULT resent-during        n=2000 workers=1 coalesce_ms=0 query_ready=0.79s reached_target=1.47s resent_in=0.07s listings=0 record_gets=4000 failed=0 | indexed share of the revisions, by share of the time: 5%:2.1% 10%:6.7% 25%:20.6% 50%:46.0% 75%:73.5% 90%:89.5% 95%:94.8% 99%:99.0% 100%:100.0%
RESULT resent-during        n=2000 workers=1 coalesce_ms=200 query_ready=0.95s reached_target=0.95s resent_in=0.05s listings=0 record_gets=2000 failed=0 | indexed share of the revisions, by share of the time: 5%:0.0% 10%:0.0% 25%:1.6% 50%:16.8% 75%:32.7% 90%:41.8% 95%:45.6% 99%:48.2% 100%:100.0%
ok  	github.com/c360studio/semengine/processor/graph-index	15.198s
```
