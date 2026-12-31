# Spec delta: service-lifecycle

## MODIFIED Requirements

### Requirement: The component manager starts store providers first

A `Start` that is not refused SHALL start the admitted lifecycle components in two phases, `component.StoreProvider`
components first and then the rest, each concurrently, and SHALL begin a phase only after every `Start` of the one
before returned. The start order recorded for `Stop` SHALL be the store providers, the components of the `graph-ingest`
factory, then the rest, each by instance name. Each `Start` SHALL get the context the manager's `Start` got, which the
manager never ends (ADR-113).

#### Scenario: A phase begins after the one before

- **WHEN** a composition has a store provider and another component
- **THEN** the other component's `Start` begins only after the provider's `Start` returned
- **AND** the test that verifies this is `TestComponentManagerStart_ProvidersRegisterBeforeConcurrentConsumers`

#### Scenario: A component gets the manager's Start context

- **WHEN** the manager starts a component
- **THEN** the context the component's `Start` receives is the one the manager's `Start` got
- **AND** the test that verifies this is `TestComponentStartContextIsTheManagersStartContext`

#### Scenario: graph-ingest stops after the components that write through it

- **WHEN** a started composition with a store provider, graph-ingest and other components is stopped, whatever their
  instance names
- **THEN** `Stop` stops the other components first, then graph-ingest, then the store provider
- **AND** the test that verifies this is `TestComponentManagerStopsGraphIngestAfterTheComponentsThatWriteThroughIt`

#### Scenario: A program stopped under load loses no rule's graph write

- **WHEN** a program is stopped, with time for its components to finish, while a rule pack whose instance name sorts
  before `graph-ingest` has entity updates queued that match a graph-writing rule, and is started again
- **THEN** every matching entity has the rule's statement
- **AND** the test that verifies this is `TestSmoke_RuleWritesWhenStoppedUnderLoad`
