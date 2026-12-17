# Proposal: test-1013-slow-tests

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:74ffcd6f5ea4

Track: `quick`: integration test files in two packages; no Requirement added or changed, no production code.
Closes #1013. Milestone `harness`.

## Why

Three integration tests take about 230 s on today's `main` (12-core Mac, `-race`). Numbers, load and method:
`notes/measurements.md`.

| Test | Time | Where it goes |
| --- | --- | --- |
| `TestSearchScorecard` | 105 to 112 s | 93 to 96 s is 500 questions asked one at a time through two verbs: 56 s waiting for replies, 37 s decoding them. Without the race detector the whole test takes 17 s. |
| `TestSmoke_WarmRestartOverALargeStore` | 81 to 89 s | 132 MB of JSON under the race detector: about 38 s to ingest it, 9 to 11 s for the test's websocket client to read it, and 29 to 35 s for the restart, of which the client's second read is 9 s more. |
| `TestLosingTheProviderKeepsWordSearch` | 35 s | Two fixed timers. graph-embedding's repair pass runs 30 s after it starts, then its next status write comes 5 s later. |

## What changes

- **`TestSearchScorecard`: four questions at a time.** Same corpus, 500 questions, replies, strict decoding and bars.
  The questions only read, and none depends on another. A prototype gave the same scores and took 40 s; eight and
  twelve at a time were no faster. A failure in a worker reaches the test as an error, so the three decoding helpers
  it uses each get a form that returns one, and their other callers do not change.
- **`TestSmoke_WarmRestartOverALargeStore`: the same waits in another order.** `awaitIndexed` waits for each index's
  readiness record and then has a websocket client read the whole store. After the restart the indexes are still
  catching up, so reading first lets both happen at once. Every wait stays. A prototype took 72 to 73 s.
  `awaitIndexed` is shared, so the other smoke tests get the new order too.
- **`TestLosingTheProviderKeepsWordSearch`: left as it is.** #797's finding holds, with one correction: the 30 s count
  from graph-embedding's start, not from the provider's return. Only a setting that nothing but tests would use
  could shorten it.

Expected saving: about 80 s of test time on this machine. CI has fewer cores and runs four packages at once, so its
saving is not known; `processor/rule` ends at about the same time as `processor/graph-query` there, so the job may
gain less than the package.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Ask the scorecard's questions four at a time.** Recommended. Other option: leave it at about 110 s. Asking fewer
  questions, or for fewer than 100 matches each, would prove less and is not proposed.
- **Keep the websocket read before the first stop.** Recommended: it is 9 s, and dropping it would stop this test
  proving that the first stack streams the large store. Other option: drop it, since the spec scenario is about the
  restarted stack.
- **Keep the 132 MB.** Recommended: the fault depends on the bytes, and the spec names the size. Storing the same
  bytes in 500 entities instead of 4,000 left ingest at 36 s.
- **Leave the provider test at 35 s**, for the reason above. Other option: a `repair_interval` setting, which is
  product surface for a test.

## Impact

`processor/graph-query`: `scorecard_integration_test.go`, `composed_integration_test.go`,
`globalsearch_integration_test.go` and `localsearch_integration_test.go`. `internal/smoke`:
`stack_integration_test.go`. PR #1063 (#994) also changes `stack_integration_test.go`, in `run` and `runStack`, not in
`awaitIndexed`. #988 will change request timeouts in graph-query's tests; whichever merges second merges `main` first.
No gate file changes: the repository has no `scripts/gate-files.sh`, so it defines none.
