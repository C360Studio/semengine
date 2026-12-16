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

## The trial

**Result: both marks are met.** All five runs at `-p 4` are green, and their median test step is 479 seconds against
828 on `main`: 42% shorter, where the proposal asks for 25%. The median whole run, first job start to last job end,
falls from 900 seconds to 555. No run failed or was replaced on either side.

The test step is `test:integration:changed` in the `Integration` job's step timings; every run below ran all 29
packages. `main` at `-p 2` is the five full runs that exist with #1004 in them: the push of #1010, three reruns of it,
and the push of #1012, which changes only guidance text.

| Commit | Run | Result | Test step | Whole run | End load, 1 / 5 / 15 minutes |
| --- | --- | --- | --- | --- | --- |
| `396ac0e4` | [49627236238, attempt 1](https://github.com/C360Studio/semengine/actions/runs/49627236238/job/152838281259) | green | 812 | 877 | 2.8 / 1.7 / 1.2 |
| `396ac0e4` | [49627236238, attempt 2](https://github.com/C360Studio/semengine/actions/runs/49627236238/job/152859485809) | green | 894 | 969 | 3.3 / 2.0 / 1.4 |
| `396ac0e4` | [49627236238, attempt 3](https://github.com/C360Studio/semengine/actions/runs/49627236238/job/152871745601) | green | 828 | 900 | 3.3 / 1.9 / 1.3 |
| `396ac0e4` | [49627236238, attempt 4](https://github.com/C360Studio/semengine/actions/runs/49627236238/job/152882746998) | green | 900 | 971 | 3.6 / 2.2 / 1.5 |
| `de33178c` | [49629863027, attempt 1](https://github.com/C360Studio/semengine/actions/runs/49629863027/job/152848997811) | green | 771 | 838 | 2.3 / 1.3 / 0.9 |

The pull request at `-p 4`, five attempts of one run at one head:

| Commit | Run | Result | Test step | Whole run | Slowest package | End load, 1 / 5 / 15 minutes |
| --- | --- | --- | --- | --- | --- | --- |
| `b9ade6bf` | [49630707235, attempt 1](https://github.com/C360Studio/semengine/actions/runs/49630707235/job/152850703186) | green | 476 | 539 | `processor/rule`, 225 | 2.7 / 2.2 / 1.3 |
| `b9ade6bf` | [49630707235, attempt 2](https://github.com/C360Studio/semengine/actions/runs/49630707235/job/152857690838) | green | 486 | 555 | `internal/smoke`, 227 | 2.7 / 2.3 / 1.4 |
| `b9ade6bf` | [49630707235, attempt 3](https://github.com/C360Studio/semengine/actions/runs/49630707235/job/152864586613) | green | 483 | 562 | `internal/smoke`, 234 | 2.5 / 2.1 / 1.2 |
| `b9ade6bf` | [49630707235, attempt 4](https://github.com/C360Studio/semengine/actions/runs/49630707235/job/152871932456) | green | 479 | 553 | `internal/smoke`, 232 | 2.7 / 2.4 / 1.4 |
| `b9ade6bf` | [49630707235, attempt 5](https://github.com/C360Studio/semengine/actions/runs/49630707235/job/152878794864) | green | 479 | 557 | `processor/graph-query`, 225 | 3.0 / 2.1 / 1.2 |

In these runs the packages took about as long beside three others as beside one (but see "Fast and slow runners").
Slowest packages, median seconds:

| Package | `main`, two at a time | Trial, four at a time |
| --- | --- | --- |
| `processor/graph-query` | 237 | 220 |
| `internal/smoke` | 237 | 227 |
| `processor/rule` | 228 | 225 |
| `processor/graph-index` | 106 | 105 |
| `processor/graph-embedding` | 88 | 89 |

Four is the number of packages running at once, not of NATS servers. A package keeps its shared server until its
`TestMain` ends (`internal/smoke/stack_integration_test.go`, `run`), and a test marked `// Own server:` starts another
beside it, so a verify run can hold more than four. The reviewer of this change saw five at once, two of them from
`internal/smoke`. Nothing caps the number, and its peak was not measured. This corrects the proposal's "up to four test
databases at once".

Not measured: more than four at a time, and several local verify runs at once on one machine. One local `task verify`
on 12 cores passed at `b9ade6bf`, with 457 seconds in this step.

## Fast and slow runners

GitHub's runners differ in speed, and the trial's five were all fast ones. `cover:check`, which this change does not
touch, shows it: 23 to 25 seconds on a fast runner, 34 to 37 on a slow one. The trial's five runs took 23 to 25; the
five of `main` took 25, 27, 29, 35 and 36. So part of the 42% is the runners. The first run after `main` was merged
in again, at `a5d7d5b0`, met a slow one. Compared like for like, with the later runs of `main` added:

| Runner (`cover:check`) | `main`, two at a time | Four at a time | Change |
| --- | --- | --- | --- |
| fast, 23 to 25 seconds | 771, 773 | 476, 479, 479, 483, 486 | 38% shorter |
| slow, 34 to 37 seconds | 886, 889, 894, 900 | 579 | 35% shorter |

Both are past the 25% asked for; the slow row rests on one run. On that run packages did slow each other:
`internal/smoke` took 319 seconds against about 269 on a slow runner of `main`, and `processor/graph-index` 170 against
about 121. The load at its end was 4.1 / 3.7 / 2.4 on 4 cores, so a slow runner has little room for more than four. The
slowest package is at about half of its 10-minute limit.

Runs not listed above:

- four at a time: [`a5d7d5b0`](https://github.com/C360Studio/semengine/actions/runs/49686376933/job/153048615392), 579 seconds
- `main`: [`18b72f8c`](https://github.com/C360Studio/semengine/actions/runs/49684277595/job/153041413867), 886
- `main`: [`2598dafd`](https://github.com/C360Studio/semengine/actions/runs/49661845681/job/152962292000), 773
- `main`: [`dcc56157`](https://github.com/C360Studio/semengine/actions/runs/49652345035/job/152928264982), 889
