# Delta: service-lifecycle

## ADDED Requirements

### Requirement: The max-delivery observer is registered and composed by default

`RegisterAll` SHALL register `NewMaxDeliveryObserverService` under `max-delivery-observer`, and `ResolveServiceConfigs`
SHALL add `max-delivery-observer`, enabled with the configuration `{}`, to every configuration that does not name it. A
configuration that sets it `"enabled": false` SHALL compose no observer.

#### Scenario: The defaults compose it

- **WHEN** `RegisterAll` has filled a registry and `ConfigureFromServices` composes a configuration whose `services`
  section does not name `max-delivery-observer`
- **THEN** the registry offers a constructor under `max-delivery-observer` and the composition holds one observer
- **AND** the test that verifies this is `TestMaxDeliveryObserverIsRegisteredAndOnByDefault`

#### Scenario: The configuration turns it off

- **WHEN** the configuration sets `max-delivery-observer` to `"enabled": false`
- **THEN** the composition holds no observer and no constructor for it is called
- **AND** the test that verifies this is `TestMaxDeliveryObserverCanBeDisabled`

### Requirement: The max-delivery observer refuses an incomplete construction

`NewMaxDeliveryObserverService` SHALL refuse, as invalid input naming what is missing or wrong, nil dependencies, a nil
NATS client, any configuration key (its configuration has none) and a key in another letter case, and SHALL do no I/O.
A nil metrics registry SHALL be accepted: the counters are then registered nowhere and the log records are still
written.

#### Scenario: Each refusal

- **WHEN** the service is constructed with nil dependencies, with no NATS client, and with `{"interval": "1s"}`
- **THEN** each construction fails with an invalid-class error naming the dependency or the key
- **AND** the test that verifies this is `TestMaxDeliveryObserverRefusesAnIncompleteConstruction`

#### Scenario: No metrics registry

- **WHEN** an observer with no metrics registry handles a valid notice
- **THEN** it writes the log record and acknowledges the notice
- **AND** the test that verifies this is `TestNilRegistryStillLogs`

### Requirement: The max-delivery observer's Start bounds Start

The service's `Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start` and a `Start`
after any `Stop` (`errs.ErrAlreadyStarted`), SHALL fail when the observer cannot start, and a refused or failed `Start`
SHALL hold nothing. Ending `Start`'s context after `Start` returned SHALL stop nothing. `Stop(ctx)` SHALL be the only
stop, with the observer's stop behaviour.

#### Scenario: The lifecycle suite

- **WHEN** the service is run through the `lifecycle-suite` checks, its failing factory building it on a closed client,
  whose `Start` is refused at once
- **THEN** every check passes, including that a failed `Start` holds nothing and that ending `Start`'s context stops
  nothing
- **AND** the test that verifies this is `TestMaxDeliveryObserverPassesTheLifecycleSuite`

### Requirement: A default composition counts a parked message

A process composed with `RegisterAll` and `ConfigureFromServices` on a configuration that does not name the observer,
after `EnsureStreams`, SHALL count a parked message on the metrics registry given in its dependencies once `StartAll`
has returned, and `StopAll` SHALL leave the durable consumer on the server.

#### Scenario: A consumer-shaped boot

- **WHEN** `EnsureStreams`, `RegisterAll`, `ConfigureFromServices` on a configuration that does not name the observer
  (the test turns `metrics` off and gives the service manager port 0, since tests bind no fixed port) and `StartAll`
  have run, and a consumer with `MaxDeliver: 3` refuses each of its three deliveries of a message
- **THEN** `semengine_nats_max_delivery_exhaustions_total` for that stream and consumer reads 1, and after `StopAll`
  the durable `semengine-max-delivery-observer` still exists
- **AND** the test that verifies this is `TestDefaultCompositionCountsAParkedMessage`
