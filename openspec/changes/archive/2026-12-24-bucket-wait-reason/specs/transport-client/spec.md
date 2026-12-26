# transport-client

## ADDED Requirements

### Requirement: A wait for a bucket ends at its timeout

`WaitForBucket` SHALL look the bucket up at once and then 500 ms after each failed lookup, until it exists, `timeout`
has passed or the caller's context ends. Each lookup's context SHALL end after 5 s, so an unanswered lookup is followed
by another while time remains. A `timeout` of zero or less SHALL be refused with an invalid-class error before any
lookup. A lookup behind a write the server is not reading is held as every other call is, and may outlast those 5 s and
`timeout`.

#### Scenario: The bucket appears during the wait

- **WHEN** another component creates the bucket after the first lookup found nothing
- **THEN** a later lookup finds it and `WaitForBucket` returns it

#### Scenario: Every lookup fails until the timeout

- **WHEN** `WaitForBucket` is called with a timeout of 750 ms on a client that is not connected
- **THEN** it returns an error once 750 ms have passed on its clock

#### Scenario: A timeout that allows no wait

- **WHEN** `WaitForBucket` is called with a timeout of zero or a negative one
- **THEN** it returns an invalid-class error and sends no lookup, whether or not the bucket exists

### Requirement: A failed wait for a bucket says why

The error of a failed `WaitForBucket` SHALL name the bucket and match, with `errors.Is`, `context.DeadlineExceeded` when
the time ran out and `context.Canceled` when the caller cancelled. It SHALL also match the error of the last lookup that
failed for a reason other than the wait's own end, when there was one.

#### Scenario: The bucket never appears

- **WHEN** the timeout passes and the server answered that the bucket does not exist
- **THEN** the error names the bucket and matches `context.DeadlineExceeded` and `jetstream.ErrBucketNotFound`

#### Scenario: The client is not connected

- **WHEN** the caller's context is cancelled while the client is not connected
- **THEN** the error matches `context.Canceled` and `ErrNotConnected`
