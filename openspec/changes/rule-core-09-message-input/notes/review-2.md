# Review 2: the failed-cleanup branch, for the cross-agent review at 13207ec2

The review of record is Codex's REQUEST CHANGES on PR #816 (issue comment 7293038423), one finding.

## Finding (HIGH): no component test of a partial Start whose rollback fails

`lifecycle-suite` "Each ported component proves its failed-cleanup branch" asks for the component's own test, named
under `proving_tests` in its ledger row, when a failed Start can keep resources. The rule processor can: `start` sets
the run state and binds its inputs one at a time (`processor.go`, `input.go` `bindInputs`), so a nats input can
accept a message whose action is slow while Start still waits for a later jetstream input's stream. If Start's context
ends there, the rollback (`lifecyclecleanup.RollbackFailedStart`, five seconds) cannot finish the held action,
`runState.drain` returns its context's error, and `cleanup` keeps the run state for a later Stop. The two lifecycle
suites fail Start before RULE_STATE, so their cleanup cannot fail; no test reached this branch.

No production code changed. The finding asked for qualification, not a fix, and the branch already behaves as the
requirement says.

### The test

`TestFailedStartCleanupRetainsExactHandlesForLaterStop` (`processor_integration_test.go`), through the real inputs and
the rig's `test_script` action, with no hook:

- Inputs, in order: `core` (nats, `rule.core.events`) and `late` (jetstream on `RULE_LATE`, which never exists).
- Start runs on its own goroutine under a context the test ends. The test waits (`probe.Await` on `held`) until the
  core subscription is recorded, publishes one keyed message on the processor's own connection (so the server has
  the subscription first), and waits on `hold.entered`: the action is running. It records `held(p)`: the executor,
  the rule state, the message path and one subscription.
- Then it ends Start's context. `waitForStream` gives up on its own only after about fifty seconds of lookups, so the
  end of the context is what fails Start.
- Asserted on Start's error: `context.Canceled` and the text `input late: stream RULE_LATE` (the startup failure, and
  the input it names); `context.DeadlineExceeded` (the rollback ran out its bound) and `drain the message path` (the
  cleanup's own error). Then `held(p)` equals the recorded list exactly, no consumer added and nothing dropped, and
  the action has run once.
- Released, the action returns; Stop returns nil; the action saw its run context live; nothing is held; the rule's
  record reads back as saved.

The test waits out the five-second rollback bound, which is the behaviour under test; it sets no deadline of its own.
It took 6.6 s under `-race`.

### Mutation checks

`GOFLAGS=-tags=integration task mutate:check -- -pkg ./processor/rule -test
TestFailedStartCleanupRetainsExactHandlesForLaterStop -file <file> -mutant <copy> -expect <line>`, three baseline runs,
three mutant runs and one after-run each. Copies kept outside the repository; the tree was never edited.

| Mutant | File | Expected | Verdict |
| --- | --- | --- | --- |
| `cleanup` clears executor, rule state and run state before returning the drain error | `processor/rule/processor.go` | `:493` (exact handles kept) | detection (the race detector also fired, as the later Stop joined nothing) |
| `cleanup` returns nil when the drain fails, keeping the handles | `processor/rule/processor.go` | `:491` | inconclusive: failed at `:492` only |
| the same mutant, rerun | `processor/rule/processor.go` | `:492` (cleanup's error) | detection |
| the guard's Start drops the rollback error from its join | `internal/lifecycleguard/guard.go` | `:491` | detection (`:492` also failed) |
| the guard's Start returns the rollback error alone, dropping the start error | `internal/lifecycleguard/guard.go` | `:489` | detection (`:490` also failed) |
| `start` ignores `bindInputs`' error, so only the later context check fails Start | `processor/rule/processor.go` | `:490` (input named) | detection |

The first run of the swallowing mutant was inconclusive because the expected line was wrong, not because the test
missed it: `RollbackFailedStart` joins its own context's `DeadlineExceeded` to whatever the cleanup returns, so `:491`
holds even when the cleanup swallows its error, and the guard still treats the rollback as failed (the later Stop
cleans up). `:492`, the cleanup's own message, is the assertion that catches a swallowed drain error; the rerun named
it and detected. The last mutant shows why the startup failure is checked by its text as well as by
`context.Canceled`: the context check after `bindInputs` carries `context.Canceled` too.

Logs, on this machine only: `.enjoy-logs/review2-m1.log`, `review2-m2-m5.log`, `review2-m2-rerun.log`.

### Ledger

The `processor/rule` row's `proving_tests` names the test as the lifecycle-suite failed-cleanup branch, and this note
beside `review-1.md`.
