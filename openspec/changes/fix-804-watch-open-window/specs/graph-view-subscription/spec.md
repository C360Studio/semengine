# graph-view-subscription Delta

## MODIFIED Requirements

### Requirement: Run returns only after everything it started has ended

`graphview.View.Run(ctx)` SHALL hold one watch of its bucket until `ctx` ends or the watch is lost, and SHALL return
only after every goroutine the view started, every hook call made by an attach or detach in progress, and the watch's
delivery have ended, or with an error joined with `kvwatch.ErrDeliveryOpen` when that delivery did not close within
`kvwatch.DrainBudget` after `ctx` ended. The watch's context SHALL end when `ctx` ends, but not while `WatchAll` runs.

#### Scenario: Started, used and stopped

- **WHEN** `Run` is started inside `synctest.Test`, a snapshot subscription and a delta-only subscription attach and
  receive changes, and the context is cancelled
- **THEN** `Run` returns `context.Canceled` and the bubble ends with no goroutine left
- **AND** the test that verifies this is `TestRunLeavesNothingBehind`

#### Scenario: Stopped with a backlogged watch

- **WHEN** `Run`'s context is cancelled while nats.go's watch delivery is blocked on a full updates buffer
- **THEN** `Run` returns only after that delivery has ended
- **AND** the test that verifies this is `TestRunLeavesNoWatchDelivery`

#### Scenario: Stopped while its watch opens

- **WHEN** `Run`'s context is cancelled inside `WatchAll`, once the server has answered the watch's consumer-create
  request
- **THEN** `Run` returns `context.Canceled` alone, without waiting out `kvwatch.DrainBudget`
- **AND** the test that verifies this is `TestRunStoppedWhileItsWatchOpens`
