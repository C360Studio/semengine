# rule-actions Specification Delta

## MODIFIED Requirements

### Requirement: Every publish refuses a reserved or empty subject

The outputs SHALL refuse to publish to a subject that starts with `$`, is in `user.response.>`, `graph.mutation.>` or
`rule-deadline.>`, or has an empty token, classified invalid and naming the subject, before the publisher is called,
whatever handler asks and whatever substitution produced the subject.

#### Scenario: A product handler publishes to the reserved space

- **WHEN** a product handler's `Run` publishes through its outputs to `user.response.x`, `$KV.B.k`, `$O.B.M.x`,
  `$JS.d.API.$KV.B.k`, `graph.mutation.entity.delete`, `rule-deadline.p.arm.r.e` or `a..b`
- **THEN** the publish fails, classified invalid, and the publisher is not called
- **AND** the test that verifies this is `TestOutputsPublish`

#### Scenario: A template fills a bucket's subject

- **WHEN** a `publish` action's subject is `$message.topic` and the message's `topic` is `$KV.ENTITY_STATES.x`
- **THEN** the action fails, classified invalid, and the bucket's key is unchanged
- **AND** the test that verifies this is `TestPublishNeverWritesABucket`

#### Scenario: A template fills a pending deadline's subject

- **WHEN** a rule's deadline is pending for an entity and another rule's `publish` action has a subject that a template
  fills with that timer's `rule-deadline.<pack>.arm.<rule>.<entity>`
- **THEN** the action fails, classified invalid, and `RULE_DEADLINES` still holds the timer
- **AND** the test that verifies this is `TestPublishNeverReplacesADeadline`

#### Scenario: Subjects that stay open

- **WHEN** a handler publishes to `KV.x`, `a.$KV.b`, `graph.mutations.x`, `rule-deadline`, `rule-deadlines.x`,
  `health.x`, `_INBOX.x` or `a.*.b`
- **THEN** the message is sent
