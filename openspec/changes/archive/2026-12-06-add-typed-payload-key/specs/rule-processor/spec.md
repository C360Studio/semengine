# Delta: rule-processor

## MODIFIED Requirements

### Requirement: A message's entity ID decides its stored state

A message SHALL be keyed by a `message.GenericJSONPayload`'s string `entity_id` or by a `message.RuleKeyed`
payload's `RuleEntityID()`, and evaluated over its record, read before and saved after. A key the shared entity-ID
validator refuses SHALL fail each rule's evaluation, classified invalid, before any action. Any other message SHALL be
evaluated unkeyed, with no record read or saved, so no gate or cap binds. Each rule SHALL log one Warn the first time
it is evaluated unkeyed.

#### Scenario: A keyed message

- **WHEN** two messages carrying `entity_id` E match a rule with `cooldown` set
- **THEN** the first runs `on_enter` and saves the record under E, and the second is held by the cooldown
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A keyed typed message

- **WHEN** two typed messages whose `RuleEntityID()` is E match a rule with `cooldown` set
- **THEN** the first runs `on_enter` and saves the record under E, and the second is held by the cooldown
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed and a generic message for one entity share a record

- **WHEN** a generic message with `entity_id` E and then a typed message whose `RuleEntityID()` is E match a rule with
  `cooldown` set
- **THEN** the first runs `on_enter`, the second is held by the cooldown, and the rule-state bucket holds one record
  for the rule, under E
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed payload is keyed only through RuleKeyed

- **WHEN** a typed payload with an `entity_id` rule field and an `EntityID()` method, and no `RuleEntityID()`, matches a
  rule twice
- **THEN** `on_enter` runs twice and the rule-state bucket holds no record for it
- **AND** the test that verifies this is `TestUnkeyedStoresNothing`

#### Scenario: An unkeyed message

- **WHEN** a typed payload with no `entity_id` matches a rule twice
- **THEN** `on_enter` runs twice, the rule-state bucket holds no record for it, and one Warn names the rule and
  `message.RuleKeyed`
- **AND** the test that verifies this is `TestUnkeyedStoresNothing`

#### Scenario: An entity_id that is not an entity ID

- **WHEN** a `GenericJSON` message's `entity_id` has three parts
- **THEN** no action runs and each rule's evaluation fails, classified invalid
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed key that is not an entity ID

- **WHEN** a typed message's `RuleEntityID()` is empty, and another's has three parts
- **THEN** no action runs for either and each rule's evaluation fails, classified invalid
- **AND** the test that verifies this is `TestMessageKey`

### Requirement: A JetStream message is settled by its rules' outcomes

A JetStream message SHALL be acknowledged when every rule's evaluation returned, failed actions included, or its payload
is not rule-readable and offers no refused rule key. It SHALL be redelivered after 5 s only when every evaluation error
was a classified transient failure before any action, no action was attempted in the delivery, and another delivery is
allowed; a terminal outcome SHALL win whatever the rule order. Otherwise it SHALL be terminated, logged once and
counted.

#### Scenario: transient

- **WHEN** the only rule fails reading its record with a transient error
- **THEN** the message is redelivered with a higher delivery count, no action has run, and `reason="transient"` is
  counted
- **AND** the test that verifies this is `TestSettlementByOutcome/transient`

#### Scenario: exhausted

- **WHEN** the same failure happens on the consumer's last allowed delivery
- **THEN** the message is terminated and `reason="exhausted"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/exhausted`

#### Scenario: decode

- **WHEN** a message cannot be decoded or fails validation
- **THEN** it is terminated, no rule is evaluated, and `reason="decode"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/decode`

#### Scenario: conflict

- **WHEN** a rule's action runs and its save meets a record another writer changed
- **THEN** the message is terminated, not redelivered, and `reason="conflict"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/conflict`

#### Scenario: invalid

- **WHEN** a rule's condition value holds a template the message cannot fill
- **THEN** no action runs, the message is terminated, and `reason="invalid"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/invalid`

#### Scenario: save

- **WHEN** a rule's action runs and its save fails with a transient store error
- **THEN** the message is terminated, not redelivered, and `reason="save"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/save`

#### Scenario: partial

- **WHEN** one rule's action runs and another rule fails transiently before any action
- **THEN** the message is terminated, not redelivered, and `reason="partial"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/partial`

#### Scenario: A terminal outcome wins over a retry

- **WHEN** one rule fails transiently before any action and another fails invalid, in either rule order
- **THEN** the message is terminated, not redelivered, and `reason="invalid"` is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/precedence`

#### Scenario: Acknowledged

- **WHEN** every rule is evaluated and one action fails, or the payload is not rule-readable and offers no rule key
- **THEN** the message is acknowledged and no message failure is counted
- **AND** the test that verifies this is `TestSettlementByOutcome/ack`

#### Scenario: A refused key on an unreadable payload

- **WHEN** a payload that implements `message.RuleKeyed` and not `message.RuleReadable` returns an empty
  `RuleEntityID()`
- **THEN** each rule's evaluation fails, classified invalid, before any action, and the decision is to terminate with
  `reason="invalid"`
- **AND** the test that verifies this is `TestMessageKey`
