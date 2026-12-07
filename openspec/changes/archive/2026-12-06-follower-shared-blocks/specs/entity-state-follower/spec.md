# Delta: entity-state-follower

## MODIFIED Requirements

### Requirement: Open waits for ENTITY_STATES within a bound

`follower.Open` SHALL wait for the `ENTITY_STATES` bucket at most `StartupAttempts` times `StartupInterval` and then
return a transient error naming the bucket, holding nothing. A zero `StartupAttempts` SHALL mean 30 attempts and a zero
`StartupInterval` 500 milliseconds. It SHALL refuse a missing input or a negative wait with an invalid-class error,
before any wait. The gauges' Prometheus subsystem SHALL be derived from the status key.

#### Scenario: A missing input

- **WHEN** `Open` is given a nil context, a nil client, an empty status key, a nil `Deliver` or a nil `Failed`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

#### Scenario: The bucket never appears

- **WHEN** `Open` is called and `ENTITY_STATES` does not exist
- **THEN** `Open` returns a transient error naming `ENTITY_STATES` after the bounded wait, and no watcher exists
- **AND** the test that verifies this is `TestFollowerOpenRefusesAbsentBucket`

#### Scenario: A zero wait takes the default

- **WHEN** `Open` is given a zero `StartupAttempts` and a zero `StartupInterval`
- **THEN** it waits for the bucket at most 30 times, 500 milliseconds apart
- **AND** the test that verifies this is `TestStartupWaitDefaults`

#### Scenario: A negative wait

- **WHEN** `Open` is given a negative `StartupAttempts` or `StartupInterval`
- **THEN** it returns an invalid-class error at once and waits for nothing
- **AND** the test that verifies this is `TestOpenRefusesMissingInputs`

## ADDED Requirements

### Requirement: An owner's query verbs are served from the verb table

`follower.ServeQueries` SHALL subscribe one handler to the subject of every `graph.QueryVerbs` entry whose responder is
the one given, in table order, and to no other subject. A declared verb with no handler SHALL be refused, naming the
verb and its subject, before any subscription is made. When a subscription fails, it SHALL return that error together
with every subscription already made. Once every subject is subscribed it SHALL log one "query handlers registered"
record listing the subjects.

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

### Requirement: The follower's input port has one definition

`follower.InputPort` SHALL return the input definition named `entity_watch`, a kv-watch of every `ENTITY_STATES` key
with no history.

#### Scenario: The default input

- **WHEN** a component's default configuration takes `InputPort()`
- **THEN** `CheckInputs` accepts it
- **AND** the test that verifies this is `TestCheckInputs`

### Requirement: CheckInputs admits one full watch of ENTITY_STATES

`follower.CheckInputs` SHALL accept a list of input definitions holding exactly one kv-watch of every
`ENTITY_STATES` key with no history, under any name, plus only the inputs the caller's admit function accepts; a nil
admit function SHALL accept none. Any other input SHALL be refused with an invalid-configuration error naming the
port, and a list with no full watch SHALL be refused, naming `ENTITY_STATES`.

#### Scenario: The one input

- **WHEN** `CheckInputs` is given `InputPort()`, or the same watch under another name
- **THEN** it returns nil
- **AND** the test that verifies this is `TestCheckInputs`

#### Scenario: An input the follower does not read

- **WHEN** `CheckInputs` is given an input that does not resolve, a second full watch, a watch with a key filter or
  history, a watch of another bucket, or a store read with a nil admit function
- **THEN** it returns an invalid-configuration error naming that port
- **AND** the test that verifies this is `TestCheckInputs`
