# Tasks: fix-804-watch-open-window

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or under hold-my-beer the judge rules instead with `Judged-by:` in
  `proposal.md`. Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [x] 2.1 `TestRunStoppedWhileItsWatchOpens` cancels `Run`'s context when the consumer-create reply reaches nats.go,
  and fails, 17 of 200 Runs returning `ErrDeliveryOpen`, against nats.go v1.55.0 with one `runtime.Gosched()` in the
  window.
- [x] 2.2 `kvwatch.Open` opens a watch under a context that ends with the caller's but not during the open;
  `graphview.View.Run` uses it. The same test then passes, 0 of 200, on that patched nats.go and on the real one.
- [x] 2.3 `kvwatch.Open`'s unit tests are shown able to fail: opening under the caller's context fails
  `TestOpenKeepsTheWatchOpenWhileItOpens`; dropping the hand-off of the caller's end fails
  `TestOpenEndsTheWatchWithItsContext`. `TestRunJoinsWatcherAcquisition`'s held `WatchAll` no longer waits for its
  context to end; it now fails on the old view code, whose watch context ended while `WatchAll` ran.
- [x] 2.4 A follow-up issue lists the other watch openers for `kvwatch.Open`: #806.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
