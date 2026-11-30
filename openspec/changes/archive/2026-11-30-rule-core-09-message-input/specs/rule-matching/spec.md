# rule-matching Specification

## MODIFIED Requirements

### Requirement: An unreadable payload is reported once per rule and type

When a message's payload does not implement `message.RuleReadable`, the rule processor SHALL NOT evaluate any rule for
that message, SHALL count each rule in `semengine_rule_unreadable_payloads_total{pack_id,rule_id,payload_type}`, and
SHALL log at Warn the rule ID, the payload type and the remedy, once for each loaded rule and payload type. Reporting
SHALL be safe for concurrent use, and the report SHALL be the only state it writes. A rule loaded again SHALL report
again.

#### Scenario: Repeated unreadable messages

- **WHEN** many messages of one unreadable payload type reach one loaded rule at once
- **THEN** exactly one Warn names that rule and payload type, and the counter rises once per message
- **AND** the test that verifies this is `TestUnreadableCounted`
