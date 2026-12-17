# Measurements, 2026-12-17

12-core Mac, test binaries built with `go test -race -tags=integration -c` at `08fb1761`, each test run alone.
Timing lines and prototypes were added with `go test -overlay`; nothing in the tree changed. Load is the one-minute
average at the start. "Seen" is the number of other test or verify processes visible at the start; "-" means it was not
counted. Measuring began once another session's `task verify` had ended, but other sessions kept working on the
machine and their tests ran during some of the later runs.

## TestSearchScorecard

| Run | Load | Seen | Total | 500 questions |
| --- | --- | --- | --- | --- |
| As it is | 11.7 | 0 | 105.0 s | 92.8 s |
| As it is, without `-race` | 5.1 | 0 | 17.5 s | 10.4 s |
| Prototype, 1 at a time | 7.1 | - | 112.1 s | 96.2 s |
| Prototype, 2 at a time | 6.1 | - | 59.4 s | 48.2 s |
| Prototype, 4 at a time | 6.0 | - | 40.7 s | 28.4 s |
| Prototype, 8 at a time | 6.1 | - | 40.2 s | 28.5 s |
| Prototype, 12 at a time | 6.3 | - | 39.9 s | 28.6 s |
| Prototype, 4 at a time, `GOMAXPROCS=4` | - | - | 39.5 s | 28.4 s |
| Prototype, 1 at a time, `GOMAXPROCS=4` | - | - | 110.0 s | 99.3 s |

The first run, by step: start 0.2 s, 2,000 creates 3.3 s, graph-index catching up 7.7 s, globalSearch replies 29.3 s and
decoding them 19.7 s, localSearch replies 26.6 s and decoding them 17.1 s, the BM25 reference 0.1 s.

The prototypes run with `GOMAXPROCS` at its default logged the same scores as the test as it is:

```text
global, plain BM25           R@1  25.4%  R@10  56.0%  MRR 0.363  over 500 questions
global, globalSearch         R@1  24.6%  R@10  56.0%  MRR 0.357  over 500 questions
local, plain BM25 in group   R@1  29.0%  R@10  60.0%  MRR 0.399  over 500 questions
local, localSearch           R@1  28.2%  R@10  59.8%  MRR 0.394  over 500 questions
```

## TestSmoke_WarmRestartOverALargeStore

"Restart" is from starting the second stack to its last snapshot applied.

| Run | Load | Seen | Total | Ingest | Restart |
| --- | --- | --- | --- | --- | --- |
| As it is | 4.2 | 0 | 86.3 s | 40.4 s | 29.2 s |
| As it is | 3.9 | 0 | 81.0 s | 38.1 s | 29.2 s |
| As it is | 8.0 | 4 | 82.4 s | 38.4 s | 30.3 s |
| As it is, websocket read timed | 5.4 | - | 89.3 s | 39.8 s | 34.5 s |
| Batches of 1,000 inputs, not 250 | 11.6 | - | 81.8 s | 37.5 s | 29.6 s |
| 2,000 entities of 64 KiB | 4.0 | 0 | 76.5 s | 36.1 s | 24.4 s |
| 1,000 entities of 128 KiB | 4.8 | 0 | 76.5 s | 35.9 s | 24.4 s |
| 500 entities of 256 KiB | 5.8 | 0 | 72.5 s | 35.6 s | 20.4 s |
| Without `-race` | 11.0 | 7 | 28.3 s | 3.6 s | 6.4 s |
| Prototype, websocket read first | 5.2 | 16 | 73.0 s | 40.2 s | 20.5 s |
| Prototype, websocket read first, again | 7.2 | 2 | 72.2 s | 39.6 s | 20.5 s |

In the run with the websocket read timed, the client's reads took 11.5 s before the stop and 8.9 s after the restart;
in the run after it, 9.0 s and 9.0 s. Ingest hardly changes with the number of entities, so it follows the bytes.

The fault still shows: with the server's default `max_pending` (64 MiB) the test failed, with and without `-race`, at
"the stack exited before the stack's StartAll to return".

## TestLosingTheProviderKeepsWordSearch

Three runs: 35.3 s, 35.3 s, 35.1 s (load 6.8 for the first, 7.4 at the start of the other two). From the test's start,
in the last two: provider down at 0.3 and 0.1 s, degraded status read at 5.3 and 5.1 s, provider back at 5.3 and 5.1
s, the failed entity embedded at 30.2 and 30.1 s, ready status read at 35.2 and 35.1 s. The timers are
`repairInterval` (`processor/graph-embedding/hop1.go:288`), whose ticker starts with the component, and
`readiness.DefaultHeartbeat` (`graph/readiness/watcher.go:90`).

## After the change

Run with `go test -race -tags=integration -count=1` on the changed tests, load 2 to 5, another session's `task verify`
running during the smoke run.

| Test | Before | After |
| --- | --- | --- |
| `TestSearchScorecard` | 105.0 s | 39.4 s, 39.2 s |
| `TestSmoke_WarmRestartOverALargeStore` | 81.0 to 89.3 s | 70.8 s |

Both scorecard runs logged the four score lines above, unchanged. All of `internal/smoke` passed in 185.5 s with the
new wait order. The two tests that restart or stop the server under a running stack then passed five more times each,
at 32.5 to 32.7 s and 27.4 to 27.5 s, and no run logged a lost websocket view.

## CI, for scale

The `Integration` job on `main`, three runs on 2026-12-17: `processor/graph-query` 224, 235 and 242 s,
`processor/rule` 219, 232 and 223 s, `internal/smoke` 220, 258 and 259 s; the whole job 545, 580 and 583 s.
