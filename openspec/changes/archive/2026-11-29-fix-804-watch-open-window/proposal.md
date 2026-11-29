# Proposal: fix-804-watch-open-window

Approved-by: cglusky (2026-11-29) <https://github.com/C360Studio/semengine/pull/805#issuecomment-7262385490> sha256:2a3916085cde

Track: `quick`. One capability changes (`graph-view-subscription`: one existing requirement's text and two new
scenarios); no `design.md`. Closes #804.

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
- `graphview.View.Run` opens its watch through `kvwatch.Open`. A `Run` whose context ends during `WatchAll` now
  waits for `WatchAll` to return, then ends the watch. This code does not bound that wait: the opener must finish
  on its own, without relying on the caller's cancel or deadline. The consumer-create request has a five-second
  timeout by default. A synchronous trace callback can still delay `WatchAll` after the reply. The time to open
  comes before, and is not part of, the `kvwatch.DrainBudget` drain that follows the watcher's `Stop`.
- **The cancellation behavior of `pkg/graphview`'s public interface changes; its exported names and signatures do
  not.** The context `Run` passes to a `WatcherSource`'s `WatchAll` no longer ends while that call runs, so a source
  that waits on `ctx.Done()` holds `Run` until it returns. The `WatcherSource` doc comment and the package README
  say so. `kvwatch.Open` is internal, and the caller still owns the connection.
- Tests: `TestRunStoppedWhileItsWatchOpens` (integration) and three `kvwatch.Open` unit tests, each shown able to
  fail. Two fakes that waited on the watch's context during the open now wait on the test instead.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Fix it in the view now, file the other watch openers** (recommended). Nine other packages open a KV watch under
  their caller's context and can meet the same window (`config`, `graph/embedding`, `graph/follower`,
  `graph/readiness`, `natsclient`, `natsclient/storagereport`, `pkg/lifecycle`, `processor/graph-ingest`,
  `service`); a follow-up issue lists each call for `kvwatch.Open`. The other option is adopting it in all of them
  here, a larger PR while every other merge waits on this flake.
- **A stop during the open waits for the opener to finish on its own** (recommended). `WatchAll` no longer gets the
  caller's cancel or deadline while it runs, so every `WatcherSource` must return without them. The consumer-create
  request has a five-second timeout by default. A synchronous trace callback can still delay `WatchAll` after the
  reply. A source that waits on `ctx.Done()` holds `Run` that long. That wait belongs to the opener and is not part of
  `kvwatch.DrainBudget`, which counts only from the watcher's `Stop`. The other option, keeping the open cancellable,
  leaves the window open; closing it then needs a nats.go change upstream.
- **A connection that closes inside the same window stays a known path.** It can leave the update channel open;
  `kvwatch.Stop` bounds the drain with `DrainBudget` after the watcher's own `Stop` returns and reports
  `kvwatch.ErrDeliveryOpen`, as its doc comment, the package README and the repository map say. Nothing in this
  repository can install nats.go's handler sooner.
