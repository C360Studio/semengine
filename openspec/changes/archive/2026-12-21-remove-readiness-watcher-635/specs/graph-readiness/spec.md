# graph-readiness Delta

## REMOVED Requirements

### Requirement: Readiness wiring is refused, not ignored

**Reason**: Its `Watcher.Run` and `Watcher.WaitForFirst` clauses name calls that are removed (ruling on #635). OpenSpec
cannot drop a scenario from a modified requirement, so the publisher's clauses move to "Publisher wiring is refused,
not ignored".

**Migration**: None for the publisher, whose refusals are unchanged. A reader of a producer's key watches
`GRAPH_STATUS` itself.

## ADDED Requirements

### Requirement: Publisher wiring is refused, not ignored

`readiness.NewPublisher` SHALL return an error, and no publisher, for a nil bucket or an empty key.
`Publisher.Publish` SHALL return an error for a nil context without writing. Neither SHALL substitute a default for a
missing value.

#### Scenario: A publisher with no key

- **WHEN** `NewPublisher` is called with a bucket and an empty key
- **THEN** it returns an error and a nil publisher

#### Scenario: A publish with a nil context

- **WHEN** `Publish` is called with a nil context
- **THEN** it returns an error and the bucket receives no write
