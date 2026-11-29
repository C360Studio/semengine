# graph-view-subscription Delta

## MODIFIED Requirements

### Requirement: Run returns only after everything it started has ended

`graphview.View.Run(ctx)` SHALL hold one watch of its bucket until `ctx` ends or the watch is lost, and SHALL return
only after every goroutine it started, every hook call an attach or detach in progress made, and the watch's
delivery have ended, or with an error joined with `kvwatch.ErrDeliveryOpen` when that delivery did not close within
`kvwatch.DrainBudget` after the watcher's own `Stop`. The context passed to `WatchAll` SHALL NOT end while it
runs, so `WatchAll` MUST return on its own.

#### Scenario: Started, used and stopped

- **WHEN** `Run` is started inside `synctest.Test`, a snapshot subscription and a delta-only subscription attach and
  receive changes, and the context is cancelled
- **THEN** `Run` returns `context.Canceled` and the bubble ends with no goroutine left
- **AND** the test that verifies this is `TestRunLeavesNothingBehind`

#### Scenario: Stopped with a backlogged watch

- **WHEN** `Run`'s context is cancelled while nats.go's watch delivery is blocked on a full updates buffer
- **THEN** `Run` returns only after that delivery has ended
- **AND** the test that verifies this is `TestRunLeavesNoWatchDelivery`

#### Scenario: Stopped while a source holds WatchAll

- **WHEN** `Run`'s context is cancelled while a `WatcherSource`'s `WatchAll` is held, and the source later returns a
  watch
- **THEN** `Run` waits, with no bound of its own, until `WatchAll` returns; the context `WatchAll` received had not
  ended while it ran, by cancel or deadline; and that wait is not part of `kvwatch.DrainBudget`
- **AND** `Run` then ends that context, stops the watch, and returns `context.Canceled`
- **AND** the test that verifies this is `TestRunJoinsWatcherAcquisition`

#### Scenario: Stopped while its watch opens

- **WHEN** `Run`'s context is cancelled inside `WatchAll`, once the server has answered the watch's consumer-create
  request
- **THEN** `Run` returns `context.Canceled` alone, without waiting out `kvwatch.DrainBudget`
- **AND** the test that verifies this is `TestRunStoppedWhileItsWatchOpens`
