# Measurement: how long Integration runs, and what each option saves

Read on 2026-12-15 from the GitHub jobs API and job logs of `ci.yml`. Times are seconds unless said otherwise.

## What ran

Pull request runs created after #977 merged (2026-12-13 18:37 UTC) up to 2026-12-15 15:44 UTC, plus one run
of #977's own branch just before it. Cancelled jobs are left out.

| Green pull request `Integration` jobs | 89, on 17 branches |
| --- | --- |
| ran no integration package | 36, median 1.0 minute |
| ran some packages | 41 |
| ran every package | 12 |
| longer than 5 / 10 / 14 minutes | 48 / 40 / 23 |
| median, all 89 | 6.8 minutes |
| median `Checks` job | 4.0 minutes |

These days were mostly a sweep of test files, which #1003 makes much cheaper, so they overstate one effect and understate
another. The table in the proposal therefore uses merged changes over a month instead.

A full run (28 of them, `main` and pull requests): job median 910, from 856 to 1,021. Of that, setup is about 32,
`cover:check` 25, and the test step outlasts the simulated package times by about 46 (compiling, mostly).
Load average at the end of the 26 runs whose log says every package was selected, on 4 cores, medians over 1, 5 and 15
minutes: 2.8, 1.5, 1.1; highest 4.4, 2.1, 1.4.
Example: [run 49389955082](https://github.com/C360Studio/semengine/actions/runs/49389955082), `main` at `1ac93950`.

## Package times

Median over the 13 full runs of `main` in the sample, all green; the sum is 1,583.

| Package | Seconds |
| --- | --- |
| `processor/rule` | 271 |
| `processor/graph-query` | 267 |
| `internal/smoke` | 241 |
| `processor/graph-index` | 102 |
| `processor/graph-embedding` | 88 |
| `output/websocket` | 66 |
| `graph/follower` | 53 |
| the other 22 | 50 or less each |

## How the options were estimated

Each option is simulated from those medians. "At a time" starts packages in name order, as `go test` was given them,
whenever a slot frees. A split puts the longest remaining package in the least loaded group, then runs each group two
at a time. The estimates leave out compiling, setup and `cover:check`. They also assume a package takes as long beside
three others as beside one. The load figures suggest that, and do not prove it: task 1.3 is the proof.

For a merged change, the selected packages come from its changed files, the import graph of `main` at `1ac93950`, the
run-everything list, and #1003's proposed rule that a `_test.go` file selects only its own package. The same replay
under today's rule gave the package count the logs show for every pull request run in the sample
except those of `claude/fix-914-smoke-restart-evidence` (3, logs show 2).

| 137 commits on `main`, 2026-11-15 to 2026-12-14 | Today | Four at a time | Two runners | Three runners |
| --- | --- | --- | --- | --- |
| average | 466 | 312 | 312 | 261 |
| median | 527 | 328 | 360 | 276 |
| over 8 minutes | 74 | 33 | 32 | 0 |
| over 10 minutes | 63 | 0 | 0 | 0 |

19 of the 137 run no integration package; 25 change a run-everything path (10 of them `ci.yml`, 10
`go.mod`).

If #1004 brought the three slowest packages to 150 each, a full run would be about 638 today, 361 at four at a time,
383 on two runners and 280 on three.

## Extra runner time of a split

Each extra runner repeats about 32 of setup and part of the compiling. One more job, or one more step in
`Required`'s path, downloads the groups' coverage profiles and runs `cover:check`. That is about 2 minutes for two
runners and 3 for three, estimated from the figures above.
