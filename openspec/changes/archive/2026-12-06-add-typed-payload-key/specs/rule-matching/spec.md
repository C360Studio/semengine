# Delta: rule-matching

## MODIFIED Requirements

### Requirement: An unreadable payload is reported once per rule and type

When a payload does not implement `message.RuleReadable` and offers no refused rule key, the rule processor SHALL NOT
evaluate any rule for the message, SHALL count each rule in
`semengine_rule_unreadable_payloads_total{pack_id,rule_id,payload_type}`, and SHALL log at Warn the rule ID, payload
type and remedy, once per loaded rule and payload type. Reporting SHALL be safe for concurrent use and SHALL be the only
state it writes. A rule loaded again SHALL report again.

#### Scenario: Repeated unreadable messages

- **WHEN** many messages of one unreadable payload type reach one loaded rule at once
- **THEN** exactly one Warn names that rule and payload type, and the counter rises once per message
- **AND** the test that verifies this is `TestUnreadableCounted`

#### Scenario: An unreadable payload offering a refused key

- **WHEN** a payload that implements `message.RuleKeyed` and not `message.RuleReadable` returns a `RuleEntityID()` of
  three parts
- **THEN** each rule's evaluation fails, classified invalid, before any action, instead of being reported unreadable
- **AND** the test that verifies this is `TestMessageKey`
