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
- **THEN** `on_enter` runs twice, the rule-state bucket holds no record for it, the messages counter counts two
  unkeyed messages, and one Warn names the rule and `message.RuleKeyed`
- **AND** the test that verifies this is `TestUnkeyedStoresNothing`

#### Scenario: An entity_id that is not an entity ID

- **WHEN** a `GenericJSON` message's `entity_id` has three parts
- **THEN** no action runs and the message is terminated with `reason="invalid"`
- **AND** the test that verifies this is `TestMessageKey`

#### Scenario: A typed key that is not an entity ID

- **WHEN** a typed message's `RuleEntityID()` is empty, and another's has three parts
- **THEN** no action runs for either and each is terminated with `reason="invalid"`
- **AND** the test that verifies this is `TestMessageKey`
