# service-lifecycle Specification

## MODIFIED Requirements

### Requirement: A component that cannot be built refuses construction

When any configured component cannot be built, construction SHALL be refused, naming every component that failed;
enabled `rule-processor` instances that fail SHALL be refused together, sorted by instance. When two enabled components
that implement `ProjectionBinder` report the same pack ID, construction SHALL be refused, naming the pack ID and both
instances, whether or not either declares projection contracts.

#### Scenario: A component cannot be built

- **WHEN** a configured component's factory returns an error
- **THEN** `NewComponentManager` returns an error naming that component and every other one that failed
- **AND** the test that verifies this is `TestComponentManagerRefusesBootWhenAComponentCannotBeBuilt`

#### Scenario: Rule-pack failures

- **WHEN** two enabled `rule-processor` instances fail to build
- **THEN** construction is refused with both named, sorted by instance
- **AND** the test that verifies this is `TestComponentManagerInitializeAggregatesEnabledRulePackFailuresDeterministically`

#### Scenario: Two rule packs share a pack ID

- **WHEN** two enabled `rule-processor` instances declaring no projection contracts share one `pack_id`, and
  `ConfigureRulePackMutations` is never called
- **THEN** construction is refused naming the pack ID and both instances
- **AND** the test that verifies this is `TestComponentManagerRefusesADuplicateRulePackID`

### Requirement: Rule-pack contracts are checked before any injection

`ConfigureRulePackMutations(m)` SHALL refuse a nil manager and SHALL run every binder's
`PreflightProjectionMutations` before it injects anything, so that one failure injects nothing. It SHALL validate each
pack ID, copy and validate each pack's contracts, refuse contracts without a NATS client, and then inject one
`projection.PredicateReconciler` per pack that has contracts. A duplicate pack ID never reaches it: construction
refuses one.

#### Scenario: A preflight fails

- **WHEN** one of two binders' preflight fails
- **THEN** no binder receives a reconciler
- **AND** the test that verifies this is `TestConfigureRulePackMutationsRefusesBeforeAnyInjection`

#### Scenario: One client per pack

- **WHEN** two packs have contracts
- **THEN** each pack's binder receives its own mutation client
- **AND** the test that verifies this is `TestConfigureRulePackMutationsInjectsOneClientPerPack`
