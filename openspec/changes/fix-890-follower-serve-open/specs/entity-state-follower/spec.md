# Delta: entity-state-follower

## MODIFIED Requirements

### Requirement: Open waits for ENTITY_STATES within a bound

`follower.Open` SHALL wait for `ENTITY_STATES` at most `StartupAttempts` times `StartupInterval`, then return a
transient error naming the bucket, or the context's error when the context ended the wait, holding nothing. A zero
`StartupAttempts` SHALL mean 30 attempts and a zero `StartupInterval` 500 ms. It SHALL refuse a missing input or a
negative wait, class invalid, before any wait. The gauges' Prometheus subsystem SHALL be derived from the status key.

#### Scenario: A missing input

- **WHEN** `Open` is given a nil context, a nil client, an empty status key, a nil `Deliver` or a nil `Failed`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

#### Scenario: The bucket never appears

- **WHEN** `Open` is called and `ENTITY_STATES` does not exist
- **THEN** `Open` returns a transient error naming `ENTITY_STATES` after the bounded wait, and no watcher exists
- **AND** the test that verifies this is `TestFollowerOpenRefusesAbsentBucket`

#### Scenario: The context ends during the wait

- **WHEN** `Open`'s context is cancelled, or its deadline expires, while `ENTITY_STATES` does not exist
- **THEN** `Open` returns no follower and an error matching the context's error with `errors.Is`, `context.Canceled`
  for cancellation and `context.DeadlineExceeded` for the expired deadline, for which `errs.IsTransient` holds and
  which does not report the bucket as unavailable
- **AND** the test that verifies this is `TestFollowerOpenReturnsTheContextsEnd`

#### Scenario: A zero wait takes the default

- **WHEN** `Open` is given a zero `StartupAttempts` and a zero `StartupInterval`
- **THEN** it waits for the bucket at most 30 times, 500 milliseconds apart
- **AND** the test that verifies this is `TestStartupWaitDefaults`

#### Scenario: A negative wait

- **WHEN** `Open` is given a negative `StartupAttempts` or `StartupInterval`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

### Requirement: An owner's query verbs are served from the verb table

`follower.ServeQueries` SHALL subscribe one handler to the subject of every `graph.QueryVerbs` entry whose responder
is the one given, in table order, and to no other subject. Before any subscription it SHALL refuse, class invalid, a
responder no verb names, a handler name not among its verbs and a verb with no handler, naming each. When a
subscription fails, it SHALL return that error with every subscription made. Then it SHALL log one "query handlers
registered" record listing the subjects.

#### Scenario: Every declared verb is served

- **WHEN** `ServeQueries` is called with a handler for each verb declared for a responder
- **THEN** a request on each declared subject reaches its handler, the logged subjects equal the table's subjects for
  that responder, and one subscription per subject is returned
- **AND** the tests that verify this are `TestServeQueriesServesTheDeclaredVerbs`,
  `TestGraphLexicalServesExactlyTheDeclaredVerbs`, `TestGraphIndexServesExactlyTheDeclaredVerbs` and
  `TestVerbsServeTableSubjects`

#### Scenario: A declared verb with no handler

- **WHEN** `ServeQueries` is called with no handler for one declared verb
- **THEN** it returns an error naming the verb and its subject and no subscription, and a request on another declared
  subject of that responder gets no responder
- **AND** the test that verifies this is `TestServeQueriesRefusesAMissingHandler`

#### Scenario: A subscribe fails part way

- **WHEN** a subscription fails after earlier subjects of the responder were subscribed
- **THEN** `ServeQueries` returns that error together with every subscription already made
- **AND** the test that verifies this is `TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure`

#### Scenario: A responder no verb names

- **WHEN** `ServeQueries` is called with a responder that no `graph.QueryVerbs` entry names
- **THEN** it returns an invalid-class error naming the responder and no subscription
- **AND** the test that verifies this is `TestServeQueriesRefusesAnUnknownResponder`

#### Scenario: A handler no verb declares

- **WHEN** `ServeQueries` is called with a handler for each verb of a responder and one more handler under a name that
  is not one of that responder's verbs
- **THEN** it returns an invalid-class error naming that handler and the responder, and no subscription, and a request
  on a declared subject of that responder gets no responder; when several handler names are not the responder's
  verbs, which one the error names is unspecified
- **AND** the test that verifies this is `TestServeQueriesRefusesAnUndeclaredHandler`
