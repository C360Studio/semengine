# Proposal: fix-804-watch-open-window

Approved-by:

Track: `quick`. One capability changes (`graph-view-subscription`, a scenario and one sentence added to an existing
requirement); no `design.md`. Closes #804.

## Why

`output/websocket`'s `RepeatedStopIsNoOp` failed once in CI: the first `Stop` waited out `kvwatch.DrainBudget` (5 s)
and returned `kvwatch.ErrDeliveryOpen` joined with `nats: invalid subscription`. The test starts the output and stops
it at once, so the stop lands while the applied-state view is opening its watch.

At nats.go v1.55.0 a KV watch subscribes, then installs the handler that closes its update channel. nats.go reads
that handler once, when the subscription's delivery goroutine exits, and the subscription unsubscribes itself when
its context ends. A context that ends between the subscribe and the install, which nats.go does not stop, leaves
the channel open for good with nothing running: the `Stop` that follows reads `invalid subscription` (already
unsubscribed) and waits out the budget, exactly the CI error. The view opens its watch under a context derived from
the one `Stop` cancels.

Reproduced with a new integration test that cancels `Run`'s context when the server's consumer-create reply reaches
nats.go. Plain nats.go v1.55.0 hits the window rarely on an unloaded Mac (0 of 4,000 Runs); one `runtime.Gosched()`
added to nats.go inside the window makes it common: **17 of 200 Runs** returned `ErrDeliveryOpen` before the fix,
**0 of 200** after. The command and the patch are on the pull request.

## What changes

- `internal/kvwatch` gains `Open`: it opens a watch under a context that ends when the caller's ends, but not while
  the open runs, and returns it with the function that ends it.
- `graphview.View.Run` opens its watch through `kvwatch.Open`. Ending `Run`'s context during `WatchAll` now lets
  `WatchAll` finish (a consumer-create request; nats.go bounds it with its own 5 s request wait), then ends the watch.
- Tests: `TestRunStoppedWhileItsWatchOpens` (integration, real nats.go) and three `kvwatch.Open` unit tests, each
  shown able to fail. Two tests whose fake watch waited for its context to end during the open
  (`TestRunJoinsWatcherAcquisition`, `TestVectorCacheRunLeavesNoWatchDelivery`) now wait on the test instead.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix it in the view now, file the other watch openers** (recommended). Nine other packages open a KV watch under
  their caller's context and can meet the same window (`config`, `graph/embedding`, `graph/follower`,
  `graph/readiness`, `natsclient`, `natsclient/storagereport`, `pkg/lifecycle`, `processor/graph-ingest`,
  `service`); a follow-up issue lists each call for `kvwatch.Open`. The other option is adopting it in all of them
  here, a larger PR while every other merge waits on this flake.
- **A stop during the open waits for the open to finish** (recommended): the watch's consumer-create request is no
  longer cut short by the caller's context, so a stop can wait for that one reply, at most nats.go's 5 s request
  wait. The other option, keeping the open cancellable, leaves the window open; closing it then needs a nats.go
  change upstream.
- **A connection that closes inside the same window stays a known path**, still bounded by `DrainBudget` and stated
  in `kvwatch.Stop`'s doc comment; nothing in this repository can install nats.go's handler sooner.
