# service-lifecycle Specification

## Purpose

`service` is the layer a SemEngine process will boot on: services that embed `BaseService`, the managers that start
and stop them, and the helpers they share. This capability states what `BaseService` promises an embedding service
(Start bounds Start, `Stop(ctx)` is the only stop, a health check every 30 seconds, ADR-113), what the profiling
server promises its caller (`MaybeStartPProf` then `Shutdown`), and what `WireGraphRuntime` does before it builds
the graph mutation client (the catalog-retention backstop, pin ADR-068 D1). The service and component managers and
the services arrive in later pull requests of the port and extend this capability or add their own.

## Requirements

### Requirement: BaseService's Start bounds Start and Stop is the only stop

`service.BaseService.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second Start and a
Start after any Stop, and a refused Start SHALL start nothing. A started `BaseService` SHALL report `StatusRunning`, run
its health check once at Start and then every 30 seconds, and SHALL keep doing so when the context given to Start ends.

#### Scenario: The Start context ends after Start

- **WHEN** a started `BaseService`'s Start context is cancelled and the clock then advances 60 seconds
- **THEN** its status is still `StatusRunning`, two more health checks have run, and a following Stop returns nil
- **AND** the tests that verify this are `TestStartContextEndingKeepsHealthChecksRunning` and
  `TestBaseServicePassesTheLifecycleSuite`

### Requirement: BaseService's Stop(ctx) is the only stop

`Stop(ctx)` SHALL be the only stop and SHALL refuse a nil context. Before `Start`, or after a `Stop` joined the health
goroutine, any non-nil `ctx` SHALL return nil. On a started unstopped `BaseService`, any non-nil `ctx` (live or ended)
SHALL cancel the run context so no new health check starts, report `StatusStopping` until exit, wait up to `ctx`, and
return `ctx`'s error if `ctx` ended, else nil with `StatusStopped` and `IsHealthy()` false.

#### Scenario: Stop is given a context that has already ended

- **WHEN** a started `BaseService`'s Stop is called with a cancelled context
- **THEN** Stop cancels the health loop so no further health check runs, returns `context.Canceled`, and a following
  Stop with a live context returns nil with status `StatusStopped`
- **AND** the test that verifies this is `TestStopWithAnEndedContextBeginsCleanupAndReportsContextError`

### Requirement: BaseService's Stop can be cut short and repeated

If the context ends while Stop waits, Stop SHALL return its error and a later Stop SHALL wait again. A repeated Stop
after one that returned nil SHALL return nil.

#### Scenario: Stop's context ends while a health check blocks

- **WHEN** a health check blocks and Stop, called with a live context, has that context cancelled while it waits
- **THEN** Stop returns `context.Canceled` and the status is `StatusStopping`; a second Stop does not return while
  the check blocks, and returns nil once it returns, with no further check run
- **AND** the test that verifies this is `TestRepeatedStopWaitsForABlockedHealthCheck`

### Requirement: BaseService passes the lifecycle suite and declares no stop sentinel

`BaseService` SHALL pass the `lifecycle-suite` checks through a test-side adapter (ADR-113). The package SHALL declare
no stop sentinel of its own; `errs.ErrAlreadyStopped` is the one.

#### Scenario: The lifecycle suite

- **WHEN** the `lifecycle-suite` checks run against a `BaseService` through the test-side adapter
- **THEN** every check passes
- **AND** the test that verifies this is `TestBaseServicePassesTheLifecycleSuite`

#### Scenario: The stop sentinel

- **WHEN** a caller must tell that a service was already stopped
- **THEN** the error to match is `errs.ErrAlreadyStopped`, and package `service` declares no other

### Requirement: A failed health check makes the service unhealthy

A started `BaseService` SHALL report `IsHealthy()` false and an unhealthy `Health()` when the check set by
`SetHealthCheck` returns an error, or when its NATS client is not healthy. It SHALL report healthy when the check
passes and the client is healthy.

#### Scenario: Failing health check

- **WHEN** a `BaseService` whose health check returns an error is started
- **THEN** after its first check `IsHealthy()` is false and `Health()` reports unhealthy
- **AND** the test that verifies this is `TestFailingHealthCheckMakesTheServiceUnhealthy`

### Requirement: The profiling server stops on Shutdown

`Shutdown(ctx)` SHALL refuse a nil context before anything else, on a nil server too; a nil server's Shutdown with a
context SHALL return nil. Otherwise Shutdown SHALL stop accepting and return nil only after every in-flight request has
finished and the serving goroutine has exited. If `ctx` ends first, it SHALL return that error, and a later Shutdown
SHALL wait again.

#### Scenario: Nil context

- **WHEN** Shutdown is called with a nil context on a started server and on a nil server
- **THEN** both calls return an invalid-class error, and the started server still serves until a later Shutdown
- **AND** the test that verifies this is `TestPProfShutdownRefusesANilContext`

#### Scenario: Shutdown under an in-flight request

- **WHEN** a request is blocked in a handler and Shutdown is called with an ended context
- **THEN** Shutdown returns `context.Canceled`; after the handler returns, a later Shutdown returns nil
- **AND** the test that verifies this is `TestPProfShutdownWaitsForAnInFlightRequest`

#### Scenario: Nothing left behind

- **WHEN** the server is started on a loopback listener inside `synctest.Test`, serves `GET /debug/pprof/` with
  status 200, and is shut down
- **THEN** Shutdown returns nil and the bubble returns
- **AND** the test that verifies this is `TestPProfServesTheIndexAndLeavesNothingRunning`

### Requirement: MaybeStartPProf starts the profiling server only when asked

`service.MaybeStartPProf(debug, port, logger)` SHALL start nothing and return nil when `debug` is false or `port` is not
positive. Otherwise it SHALL bind `:port` before it returns and serve `http.DefaultServeMux`; when the bind fails it
SHALL log a Warn naming the port and the error on `logger` (`slog.Default()` when nil), start nothing and return nil.

#### Scenario: Disabled

- **WHEN** `MaybeStartPProf(false, 1, logger)` is called
- **THEN** it returns nil, and that nil server's Shutdown with a live context returns nil
- **AND** the test that verifies this is `TestMaybeStartPProfDisabledStartsNothing`

#### Scenario: Port already bound

- **WHEN** `MaybeStartPProf(true, port, logger)` is called with the port of a listener the test holds
- **THEN** it returns nil, and `logger` has recorded one Warn naming that port
- **AND** the test that verifies this is `TestMaybeStartPProfLogsABindFailure`

### Requirement: WireGraphRuntime cleans catalog retention first

`service.WireGraphRuntime(ctx, client, logger, contracts...)` SHALL run the catalog-retention backstop
(`kvcatalog.EnsureCatalogRetentionClean`, pin ADR-068 D1) before it builds the graph mutation client, SHALL return
the backstop's error and no client when it fails, including for a nil context, and SHALL start no goroutine
(pin ADR-091).

#### Scenario: A catalog bucket left with a foreign TTL

- **WHEN** `EMBEDDING_INDEX` exists with a 7-day TTL and a stored key, and `WireGraphRuntime` is called
- **THEN** it returns a mutation client, the bucket's TTL is 0, and the key is still stored
- **AND** the test that verifies this is `TestWireGraphRuntimeStripsAForeignTTL`

#### Scenario: Nil context

- **WHEN** `WireGraphRuntime` is called with a nil context
- **THEN** it returns an invalid-class error and no client
- **AND** the test that verifies this is `TestWireGraphRuntimeRefusesANilContext`

### Requirement: The service manager's StartAll bounds StartAll

`service.Manager.StartAll(ctx)` SHALL refuse a nil context, a context that has already ended, a second `StartAll` and a
`StartAll` after `StopAll` (`errs.ErrAlreadyStarted`), and a refused `StartAll` SHALL start nothing. Otherwise it SHALL
seal the composition, bind its main listener and the metrics server it claimed before it starts any service, start every
service in registration order, and commit the full route set and readiness only after every service started.

#### Scenario: The main port is already bound

- **WHEN** `StartAll` is called with the port of a listener the test holds
- **THEN** it returns the bind error and no service's `Start` has been called
- **AND** the test that verifies this is `TestStartAllMainBindFailureStartsNoService`

### Requirement: A failed StartAll rolls back what it started

A failure at any step of `StartAll` SHALL be returned joined with the rollback's error, and the rollback SHALL stop what
had started; a rollback that fails SHALL be run again by `StopAll`.

#### Scenario: A service fails to start

- **WHEN** the second of two services returns an error from `Start` during `StartAll`
- **THEN** `StartAll` returns that error, the first service has been stopped, and the main listener no longer
  accepts connections
- **AND** the test that verifies this is `TestStartAllRollsBackFailedChildStartWithDetachedBoundedContext`

### Requirement: Ending the StartAll context stops nothing

Ending the context given to `StartAll` after it returned SHALL stop nothing: no service, no health publishing, no
listener, and no request's context. The manager and the metrics service SHALL pass the `lifecycle-suite` checks through
test-side adapters (ADR-113).

#### Scenario: The StartAll context ends after StartAll

- **WHEN** a manager composing a child `BaseService` and the metrics service is started and its `StartAll` context
  is then cancelled
- **THEN** its main listener, health publisher, metrics server and child service are all still held, a request
  served afterwards sees a request context that has not ended, and a following `StopAll` returns nil
- **AND** the tests that verify this are `TestManagerPassesTheLifecycleSuite` and
  `TestRequestContextOutlivesStartContext`

### Requirement: The service manager's StopAll is the only stop

`StopAll(ctx)` SHALL be the only stop and SHALL refuse a nil context. Before `StartAll` it SHALL return nil if no
health listener started, else stop accepting on it and bound its drain wait by `ctx`. After full release, `StopAll`
SHALL return nil and stop nothing. On a started unstopped manager, any non-nil `ctx` (live or ended) SHALL clear
readiness, initiate teardown across all owned resources, and return `ctx`'s error if `ctx` ends first or had ended.

#### Scenario: StopAll is given a context that has already ended

- **WHEN** a started manager's `StopAll` is called with a cancelled context
- **THEN** `StopAll` calls each started service's `Stop` with that context, stops the health publisher and listeners,
  and returns `context.Canceled`; a following `StopAll` with a live context returns nil
- **AND** the test that verifies this is `TestStopAllWithAnEndedContextBeginsTeardownAndReportsContextError`

### Requirement: StopAll releases services, publisher, listeners and metrics server in order

For any non-nil context on a started manager, `StopAll` SHALL stop every service in reverse registration order, then the
health publisher, the listeners and the metrics server, and return nil only when all are released and `ctx` has not
ended; a listener SHALL stop accepting and `StopAll` SHALL wait up to `ctx` for its in-flight requests.

#### Scenario: Services stop in reverse registration order

- **WHEN** a started manager holding several services is stopped with a live context
- **THEN** the services are stopped in reverse registration order, then the health publisher, the listeners and the
  metrics server, and `StopAll` returns nil once all are released

### Requirement: StopAll cuts open connections when its context ends

If `ctx` ends before `StopAll` has released everything, `StopAll` SHALL close every connection still open on its
listeners, ending each open request's context, and return that error; a later `StopAll` SHALL return nil only once every
handler has returned.

#### Scenario: StopAll's context ends while a request is open

- **WHEN** a handler on the main listener waits for its request context to end and then for a release, and `StopAll`
  is called with a 100 ms context
- **THEN** `StopAll` returns `context.DeadlineExceeded`, the handler has seen its request context end, and a new
  connection to the listener is refused; a second `StopAll` does not return before the release, and returns nil
  after it
- **AND** the test that verifies this is `TestStopAllCutsOpenConnectionsAtItsDeadline`

### Requirement: StopAll counts a service already stopped as stopped

`StopAll` SHALL treat a service whose `Stop` returns nil or `errs.ErrAlreadyStopped` as stopped. Any other error
SHALL be returned naming the service, the services after it SHALL still be stopped, and the next `StopAll` SHALL call
every service's `Stop` again. `service` SHALL declare no stop sentinel of its own.

#### Scenario: One service was already stopped

- **WHEN** a started manager holds one service whose `Stop` returns `errs.ErrAlreadyStopped` and one whose `Stop`
  returns nil, and `StopAll` is called
- **THEN** `StopAll` returns nil and each service's `Stop` was called once
- **AND** the test that verifies this is `TestStopAllCountsAlreadyStoppedAsStopped`

#### Scenario: One service fails to stop

- **WHEN** one service's `Stop` returns an error during `StopAll`
- **THEN** `StopAll` returns an error naming that service, the other service was stopped, and a second `StopAll`
  calls the failing service's `Stop` again
- **AND** the test that verifies this is `TestStopAllRetainsServiceAuthorityAfterFailure`

### Requirement: Every composition has a component manager

`ConfigureFromServices` and `StartAll` SHALL refuse a composition with no `component-manager` service, naming the
missing constructor when none is registered. Once `StartAll` has sealed the composition, `RegisterInstance`,
`CreateService` and `ConfigureFromServices` SHALL return a `*service.CompositionSealedError`.

#### Scenario: Only the metrics constructor is registered

- **WHEN** a registry holding only the `metrics` constructor configures a manager with no `services` section
- **THEN** `ConfigureFromServices` returns an error reading `create configured service component-manager: no
  constructor registered for service component-manager`
- **AND** the test that verifies this is `TestConfigureRefusesACompositionWithoutAComponentManager`

#### Scenario: A service is added after StartAll

- **WHEN** `CreateService` is called on a manager whose `StartAll` returned nil
- **THEN** it returns a `*service.CompositionSealedError` and the service is not added
- **AND** the test that verifies this is `TestCreateServiceRefusedAfterStartAll`

### Requirement: The service manager publishes health and counts its drops

With a NATS client, the manager SHALL publish one JSON object with the keys `timestamp`, `name`, `status` and `health`
for every composed service on `health.service.<name>` at once when `StartAll`, after every service has started, starts
the publisher, and then every 5 seconds until `StopAll`; with none it SHALL publish nothing.

#### Scenario: Publish at StartAll

- **WHEN** a manager with a connected client and a stream on `health.>` starts a service named `probe`
- **THEN** a message on `health.service.probe` arrives with `name` equal to `probe` and `status` equal to `running`
- **AND** the test that verifies this is `TestHealthPublisherPublishesEachServiceAtStart`

### Requirement: A failed health publish is counted and does not stop the loop

A publish or encode that fails SHALL increment `semengine_errors_total{service="service-manager",type="health_publish"}`
on the injected metrics registry, SHALL be logged at Debug naming the subject, and SHALL not stop the loop.

#### Scenario: Publish fails

- **WHEN** a manager whose NATS client is not connected completes `StartAll`
- **THEN** `StartAll` returns nil and `semengine_errors_total{service="service-manager",type="health_publish"}` is at
  least 1
- **AND** the test that verifies this is `TestHealthPublishFailureIsCounted`

### Requirement: The metrics service serves on its own or through the manager

`service.NewMetrics` SHALL default `port` to 9090 and `path` to `/metrics`. The metrics listener, standalone or claimed
by the manager, SHALL bind `port` on the IP address in `host`, or on every interface when that is absent or empty;
`service.NewMetrics` SHALL refuse any other `host`. Standalone, `Metrics.Start(ctx)` SHALL bind its port before it
returns, returning a bind failure and holding nothing, and `Stop` SHALL stop its server and its health check.

#### Scenario: Standalone bind failure

- **WHEN** `Metrics.Start` is called with the port of a listener the test holds
- **THEN** it returns an error and the service holds no server
- **AND** the test that verifies this is `TestMetricsStartReportsServerBindFailureBeforeReturning`

#### Scenario: The lifecycle floor

- **WHEN** the lifecycle suite runs against a standalone `Metrics` on a test listener
- **THEN** every check passes, `StartContextEndStopsNothing` included
- **AND** the test that verifies this is `TestMetricsPassesTheLifecycleSuite`

#### Scenario: The metrics listener's address

- **WHEN** the metrics server starts, standalone and through the manager, with `host` set to `127.0.0.1`, set to `::1`,
  and empty
- **THEN** the first listener's own address is `127.0.0.1`, the second's is `::1`, and the third's is the unspecified
  address, which is every interface
- **AND** the test that verifies this is `TestMetricsListenerBindsHost`

#### Scenario: A metrics host that is not an IP address

- **WHEN** `ConfigureFromServices` is given a metrics `host` of `127.0.0.1:9090`, `[::1]`, `localhost` or `null`
- **THEN** it returns an error naming `host`
- **AND** the test that verifies this is `TestConfigureRefusesMetricsHostThatIsNotAnIPAddress`

### Requirement: The manager can claim the metrics server

When the manager has claimed its server, the manager SHALL start that server before any service starts and stop it after
every service stopped, and `Metrics` SHALL report healthy only while that server serves. A claim after `Metrics.Start`
or `Stop` was called, or a second claim, SHALL be refused.

#### Scenario: Claim after Start

- **WHEN** a started `Metrics` is asked for its server by the manager
- **THEN** the claim returns an error wrapping `errs.ErrAlreadyStarted`
- **AND** the test that verifies this is `TestMetricsRefusesAClaimAfterStart`

### Requirement: A service configuration key in another letter case is refused

A service payload decoded strictly (the service manager's, the metrics service's, the heartbeat service's, the
metrics forwarder's and the log forwarder's) SHALL be refused when a key differs only in letter case from the name of
the field it decodes into, in any struct field, pointer or map value the payload type reaches, with an error naming
the key as written and as declared. This SHALL be the same check `config` applies to its own document.

#### Scenario: A metrics key in another letter case

- **WHEN** `service.NewMetrics` is given `{"Port":9091}`
- **THEN** it returns an error containing `config key Port must be written port` and no service
- **AND** the test that verifies this is `TestServiceConfigRefusesKeyInAnotherCase`

#### Scenario: A heartbeat or forwarder key in another letter case

- **WHEN** `NewHeartbeatService` is given `{"Interval":"30s"}`, or `NewMetricsForwarderService` is given
  `{"Push_Interval":"5s"}` or `{"Include_Go_Metrics":true}`
- **THEN** each returns an invalid-class error naming the key as written and no service
- **AND** the tests that verify this are `TestHeartbeatConstructionRefusals` and
  `TestMetricsForwarderConstructionRefusals`

#### Scenario: A log forwarder key in another letter case

- **WHEN** `NewLogForwarderService` is given `{"Min_Level":"debug"}` or `{"Exclude_Sources":["a"]}`
- **THEN** it returns an invalid-class error naming the key as written and no service
- **AND** the test that verifies this is `TestLogForwarderConstructionRefusals`

### Requirement: A guard test fails when a payload reaches a shape the letter-case check does not walk

A guard test SHALL fail if `config.Config`, `service.ManagerConfig`, `service.MetricsConfig`, `service.HeartbeatConfig`,
`service.MetricsForwarderConfig` or `service.LogForwarderConfig` reaches a shape the check does not walk: an embedded
struct, a slice or array of structs or maps, or a type that decodes itself.

#### Scenario: A payload type grows a shape the check does not walk

- **WHEN** the guard runs over the six payload types, and over a type with each unwalked shape
- **THEN** it reports nothing for the six, and names each unwalked shape
- **AND** the tests that verify this are `TestPayloadTypesReachOnlyShapesTheLetterCaseCheckWalks` and
  `TestLetterCaseWalkerGapsDetectsEachShape`

### Requirement: The component manager's Start bounds Start

`ComponentManager.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start` and a
`Start` after `Stop` (`errs.ErrAlreadyStarted`), and a refused `Start` SHALL start nothing. Ending `Start`'s context
after `Start` returned SHALL stop nothing the manager owns. The manager SHALL pass the `lifecycle-suite` checks through
a test-side adapter.

#### Scenario: The Start context ends after Start

- **WHEN** a component manager composing a component that follows ADR-113 is started and its `Start` context is then
  cancelled
- **THEN** the base service, the health publisher and the component's work are all still held,
  and a following `Stop` returns nil
- **AND** the tests that verify this are `TestComponentManagerPassesTheLifecycleSuite` and
  `TestComponentStartContextIsTheManagersStartContext`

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

### Requirement: A failed component Start rolls back what was launched

A failed `Start` SHALL return every failure joined, each naming its component, after one rollback that stops every
launched component in reverse launch order; what that rollback could not stop SHALL be stopped by the next `Stop`.

#### Scenario: A failed Start's cleanup fails

- **WHEN** a held `Start` fails while `Stop` waits, and one component's rollback `Stop` is armed to fail once
- **THEN** `Start` returns both errors, and the waiting `Stop` calls that component's `Stop` again and returns nil
- **AND** the tests that verify this are `TestStopDuringAFailingStartStopsWhatTheRollbackLeft` and
  `TestComponentManagerFailedStartCleanupFailureRetainsAuthorityForLaterStop`

### Requirement: The component manager's Stop is the only stop and waits for a Start in progress

`Stop(ctx)` SHALL be the only stop and SHALL refuse a nil context. Before `Start` or after full release, any non-nil
`ctx` SHALL return nil. During `Start`, `Stop` SHALL wait up to `ctx` for `Start` to finish. Otherwise any non-nil `ctx`
(live or ended) SHALL deregister provided stores, call `Stop(ctx)` on every started unstopped lifecycle component in
reverse start order, and stop the health publisher and base service, returning nil only once all release and `ctx` is
live.

#### Scenario: Stop during Start

- **WHEN** one component's `Start` is held open and `Stop` is called
- **THEN** `Stop` does not return before that `Start` returns, then stops each component once in reverse order and
  returns nil
- **AND** the test that verifies this is `TestStopDuringStartWaitsForComponentStarts`

#### Scenario: Expired Stop context still stops remaining components

- **WHEN** the last-started component blocks until `Stop`'s context expires while earlier-started components (including
  a `StoreProvider`) are still running
- **THEN** `Stop` still deregisters provided stores and calls `Stop` on every remaining started component in reverse
  start order (initiating each component's cleanup while each started component returns `ctx`'s error), and once the
  blocking component is released a second `Stop` with a live context calls `Stop` only on components whose earlier
  `Stop` returned an error (without re-running any `component.Lifecycle` cleanup that already finished) and returns nil
- **AND** the test that verifies this is `TestComponentManagerStopTimeoutStillStopsRemainingComponents`

### Requirement: A component whose Stop failed is stopped again

A component whose `Stop` returned an error SHALL be stopped again by the next `Stop`; one whose `Stop` returned nil
SHALL not be called again.

#### Scenario: A failed Stop is retried

- **WHEN** a started manager's `Stop` returns an error because one component's `Stop` failed
- **THEN** the next `Stop` calls only that component's `Stop` again, and returns nil once it succeeds
- **AND** the tests that verify this are `TestStopRetriesOnlyComponentsThatDidNotStop` and
  `TestPropComponentManagerStopHistory`

### Requirement: The component manager composes the boot set once

`NewComponentManager(raw, deps)` SHALL decode `raw` strictly and refuse every key, naming it, and SHALL refuse a nil
`deps`, a nil `deps.Manager`, a configuration manager with no configuration and a nil `deps.ComponentRegistry`. It SHALL
read the configuration once and build each enabled component through `Registry.CreateComponent`. Writes to the
configuration after construction SHALL not change the composed set.

#### Scenario: A nil component registry

- **WHEN** `NewComponentManager` is given dependencies with no component registry
- **THEN** it returns an error saying the component manager requires a component registry
- **AND** the test that verifies this is `TestNewComponentManagerRefusesANilComponentRegistry`

#### Scenario: A key in the payload

- **WHEN** the component manager's payload is `{"enabled_components": []}`
- **THEN** construction is refused naming `enabled_components`
- **AND** the test that verifies this is `TestComponentManagerConfigRefusesEveryKey`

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

### Requirement: An error finding in the boot composition refuses construction

`NewComponentManager` SHALL run `composition.AnalyzeConfigured` over the admitted declarations, the configuration's
explicit streams and its components, log every finding, keep the result, and refuse construction when any finding has
error severity, naming each; then it SHALL seal the component registry.

#### Scenario: An error finding refuses construction

- **WHEN** the boot composition has a finding of error severity
- **THEN** `NewComponentManager` returns an error naming the finding, and nothing is started
- **AND** the test that verifies this is `TestComponentManagerRefusesBootOnErrorFinding`

#### Scenario: A warning finding does not

- **WHEN** the boot composition's findings are all warnings, a `missing_responder` among them
- **THEN** `NewComponentManager` succeeds and keeps the warnings
- **AND** the test that verifies this is `TestBootWarnsOfMissingResponder`

### Requirement: Providers start before consumers and own their stores

After a `component.StoreProvider`'s `Start` returns nil, the component manager SHALL register its provided stores in
the store registry in instance order, and SHALL refuse an empty instance name, a nil store or an instance another
component holds, removing that provider's registrations from the same call and failing its start. No consumer SHALL be
started before every provider's `Start` returned. `Stop` SHALL remove a provider's stores from the registry before it
calls that provider's `Stop`.

#### Scenario: Providers register before consumers start

- **WHEN** a composition has a provider and a consumer
- **THEN** the consumer's `Start` begins only after the provider's stores are in the registry
- **AND** the test that verifies this is `TestComponentManagerStart_ProvidersRegisterBeforeConcurrentConsumers`

#### Scenario: A duplicate instance

- **WHEN** a second provider claims a store instance the first holds
- **THEN** the claim is refused, the first provider's store is untouched, and the second provider's other
  registrations from that call are removed
- **AND** the tests that verify this are `TestDuplicateOwnership_RefusedNotClobbered` and
  `TestDuplicateOwnership_RollsBackOnlyRivalRegistrations`

#### Scenario: Stores leave before the provider stops

- **WHEN** a started provider is stopped
- **THEN** its stores are gone from the registry when its `Stop` is called
- **AND** the test that verifies this is `TestComponentManagerRunningStopDeregistersStoreBeforeLiveChildStop`

### Requirement: Component health is published and its drops counted

With a NATS client, the component manager SHALL publish `{"timestamp","name","health"}` for each admitted component on
`health.component.<name>` once when `Start` returns and every 5 seconds until `Stop`; with none it SHALL publish
nothing. A publish or encode that fails SHALL increment
`semengine_errors_total{service="component-manager",type="health_publish"}` and log at Debug naming the subject, and
publishing SHALL go on. A failed `Start` SHALL launch no publisher.

#### Scenario: Publish fails

- **WHEN** the manager's NATS client is not connected
- **THEN** each failed publish increments the error count with `type="health_publish"`
- **AND** the test that verifies this is `TestComponentHealthPublishFailureIsCounted`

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

### Requirement: The component manager's reads wait on no lock and not on Stop

The component manager's set of components SHALL be fixed at construction, and each component's state (its lifecycle
state, last error, startup counts, provided stores and whether its `Stop` returned nil) SHALL be held on its own, under
no manager-wide lock.

#### Scenario: The component set is fixed

- **WHEN** the component list is read before `Start`, after it, after `Stop` and after a failed `Start`, and a
  `withComponents` callback writes a component's `State`
- **THEN** every read gives the same names and start positions, and the write changes nothing the manager reports
- **AND** the tests that verify this are `TestComponentListIsFixedAtConstruction` and
  `TestComponentReadsRaceStartAndStop`

### Requirement: A component read does not wait for Start or Stop

A read of component state or health (`GetComponentStatus`, `GetComponentHealth`, the health publisher and the
`/components` routes) SHALL not wait for any component's `Start` or `Stop` and SHALL not be refused during or after
`Stop`; a read during or after `Stop` SHALL ask the component itself.

#### Scenario: A read while a component's Start is blocked

- **WHEN** one component's `Start` is held open by the test
- **THEN** `GetComponentStatus`, `GetComponentHealth` and `/components/status/{name}` return, and a sibling whose
  `Start` returned reads `StateStarted`
- **AND** the test that verifies this is `TestComponentReadsReturnWhileAComponentStartIsBlocked`

#### Scenario: A read while a component's Stop is blocked

- **WHEN** one component's `Stop` is held open by the test
- **THEN** the same reads return
- **AND** the tests that verify this are `TestComponentReadsReturnWhileAComponentStopIsBlocked` and
  `TestGraphIngestHealthAndDataFlowAnswerDuringAndAfterStop`

#### Scenario: A read after Stop asks the component

- **WHEN** a started manager has been stopped
- **THEN** `GetComponentHealth` and `/components/health` return each component's own answer after its `Stop`
- **AND** the test that verifies this is `TestComponentHealthAfterStopAsksEachComponent`

### Requirement: A component's Health, DataFlow and DebugStatus answer at any time

A component's `Health`, `DataFlow` and `DebugStatus` SHALL be callable at any time, during `Start` or `Stop` and after
`Stop`, and return without waiting for either; this is tested for the components in this module and review only for
others.

#### Scenario: Graph ingest answers during and after Stop

- **WHEN** the `graph-ingest` component's `Health` and `DataFlow` are called during and after its `Stop`
- **THEN** each call returns without waiting for `Stop`
- **AND** the test that verifies this is `TestGraphIngestHealthAndDataFlowAnswerDuringAndAfterStop`

### Requirement: The component manager's health reads every component

The component manager's own health check SHALL read every component's state each time it runs and SHALL report
unhealthy when any component is in `StateFailed`, naming each such component in name order with its last error, and
healthy otherwise. It SHALL never answer healthy without reading every component: no answer stands in for a state it
could not read, whether or not `Start` has completed.

#### Scenario: A component left failed by a rollback

- **WHEN** a component's `Start` fails and its rollback `Stop` fails too
- **THEN** the health check reports unhealthy, naming that component and carrying its error
- **AND** the test that verifies this is `TestComponentManagerHealthNamesAComponentLeftFailedByARollback`

#### Scenario: Two failed components

- **WHEN** a `Stop` leaves two components failed
- **THEN** the health check names both, each carrying its error, and a retried `Stop` that succeeds clears it
- **AND** the test that verifies this is `TestComponentManagerHealthNamesEveryFailedComponent`

### Requirement: The message logger's construction refuses an incomplete composition

`NewMessageLoggerService` SHALL refuse, as invalid data and naming the input: an unknown configuration key or a key in
another letter case, a nil NATS client, a nil payload registry, `"*"` in `monitor_subjects` (the default) without a
component registry, `max_entries` below 0 or above 100000, and `sample_rate` below 0.

#### Scenario: A refused construction

- **WHEN** the constructor is given a nil NATS client, a nil payload registry, `"*"` with no component registry, an
  out-of-range `max_entries`, a negative `sample_rate` or an unknown key
- **THEN** it returns an invalid-class error naming the input and no service
- **AND** the test that verifies this is `TestMessageLoggerConstructionRefusals`

### Requirement: The message logger's defaults have one home

Defaults SHALL have one home: 0 `max_entries` means 10000, 0 `sample_rate` means every message, and an empty
`monitor_subjects` means `["*"]`.

#### Scenario: Omitted fields take the defaults

- **WHEN** `max_entries` is 0, `sample_rate` is 0 and `monitor_subjects` is empty
- **THEN** the logger applies 10000 entries, every message, and `["*"]`

### Requirement: The message logger is registered and runs only when enabled

`RegisterAll` SHALL register the constructor under `message-logger`, and `ResolveServiceConfigs` SHALL NOT add it: the
service runs only when the configuration enables it.

#### Scenario: The constructor is registered and not added by default

- **WHEN** `RegisterAll` has filled a registry and `ResolveServiceConfigs` resolves a configuration that does not enable
  the logger
- **THEN** the registry offers a constructor under `message-logger` and the resolved services do not include it

### Requirement: The message logger's Start bounds Start and Stop is the only stop

`MessageLogger.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start` and a `Start`
after any `Stop` (`errs.ErrAlreadyStarted`), and a refused `Start` SHALL hold nothing. Ending `Start`'s context after
`Start` returned SHALL stop nothing: later messages are stored.

#### Scenario: The lifecycle suite

- **WHEN** the message logger is run through the `lifecycle-suite` checks
- **THEN** every check passes, including that a failed `Start` holds nothing and that ending `Start`'s context stops
  nothing
- **AND** the test that verifies this is `TestMessageLoggerPassesTheLifecycleSuite`

#### Scenario: Messages are still stored after the Start context ends

- **WHEN** the context given to `Start`, under which the logger subscribed, is cancelled after `Start` returned and a
  message is published
- **THEN** the message is stored
- **AND** the test that verifies this is `TestMessageLoggerKeepsCapturingAfterStartContextEnds`

### Requirement: The message logger's subscribes run under Start's context

`Start` SHALL make each subscribe under its context, check that context before each subscribe and once more after the
last subscribe, before it logs that it started, and, if it has ended at any of these checks, return that error and
release everything the logger holds (ADR-113). A subscribe that `Start`'s context ends records its subject as failed,
and the next check fails `Start`.

#### Scenario: A Start context that ends after the last subscribe

- **WHEN** the context given to `Start` is cancelled after its last subscribe succeeded, while `Start` still logs that
  subscribe
- **THEN** `Start` returns an error matching `context.Canceled`, logs no "MessageLogger started" record, holds nothing,
  and a later `Stop` returns nil
- **AND** the test that verifies this is `TestMessageLoggerStartFailsWhenItsContextEndsAfterSubscribing`

#### Scenario: How long Start runs past its context's end is not promised

- **WHEN** `Start`'s context ends while `Start` is subscribing
- **THEN** the context ends a subscribe's wait for the server's answer, but not the waits for the connection that
  transport-client's "A write the server is not reading holds the connection" states, so how long `Start` can run past
  its context's end is not promised

One exception is declared: when `Start`'s context cuts a subscribe after its SUB was sent, the NATS client removes
that subscription and returns none, so the logger never holds it. A message delivered to it before its removal can
still be stored after `Start` failed. The NATS client owns that callback, and its `Close` waits for it.

Not covered by a test, and reviewed only:

- that `Start`'s subscribes run under its context rather than the run context, and a context that ends between two
  subscribes of one `Start` or during a subscribe's wait for the server's answer (these need a hook this repository
  does not keep in production code, or a server that withholds its answer, which the logger's tests on the shared
  server do not have);
- a message stored by the handler of a subscribe that a failed `Start` cut.

### Requirement: The message logger's Stop drains and releases what it holds

`Stop(ctx)` SHALL refuse a nil context. For any non-nil `ctx` (live or ended), it SHALL fence new KV watch streams and,
when started and unstopped, end the subscribe retry and wait up to `ctx` for it, initiate drain on each subscription so
a message being handled when a live `Stop` begins is stored, cancel the run context, end open KV watch streams and wait
for their watchers, and stop the base service, returning nil only once all release and `ctx` has not ended.

#### Scenario: Stop stores the message being handled

- **WHEN** `Stop` begins while one message's handler is still running
- **THEN** `Stop` returns nil and that message and the one published after it are stored
- **AND** the test that verifies this is `TestMessageLoggerStopDrainsInFlightMessage`

#### Scenario: Stop ends open watch streams

- **WHEN** `Stop` runs while a KV watch stream is open
- **THEN** `Stop` returns nil, the stream's body reaches its end and no stream is left open
- **AND** the test that verifies this is `TestMessageLoggerStopEndsOpenWatchStreams`

#### Scenario: Ended Stop context fences watches and cancels loops

- **WHEN** `Stop` is called with an already-cancelled context while a subscription drain does not complete immediately
- **THEN** `Stop` fences new watch streams, cancels the run context, ends open watch streams, initiates base-service
  stop, and returns `context.Canceled`; a subsequent `Stop` with a live context returns nil
- **AND** the test that verifies this is `TestMessageLoggerStopWithEndedContextInitiatesTeardown`

Not covered by a test, and reviewed only:

- a `Stop` that must wait for a subscribe retry still running (`TestMessageLoggerRetriesSubscribeUntilConnected` stops
  the logger after the retry has ended, so it cannot tell a joined retry from an unjoined one).

### Requirement: The message logger's Stop can be retried and stores nothing after it

If its context ends first, or a drain fails, `Stop` SHALL return that error and leave what is not yet released for the
next `Stop`, which runs the same steps. A `Stop` after one that returned nil SHALL return nil; a `Stop` while another
runs SHALL be refused as transient. A message published after `Stop` SHALL NOT be stored.

#### Scenario: A failed Stop is retried

- **WHEN** the first `Stop` returns its context's error while a handler is held
- **THEN** a second `Stop` does not return nil until the handler is released, and a third `Stop` returns nil
- **AND** the test that verifies this is `TestMessageLoggerFailedStopIsRetried`

#### Scenario: Nothing is stored after Stop

- **WHEN** a message is published after `Stop` returned
- **THEN** it is not stored
- **AND** the test that verifies this is `TestMessageLoggerIgnoresPublishesAfterStop`

### Requirement: The logger drops a message whose handler context has ended

The logger SHALL NOT store a message whose handler context has ended. It SHALL log each such message at Warn, naming the
subject, and count it in `dropped_messages`, not in `total_messages`. The NATS client ends a handler's context after its
`Close` has begun (transport-client, "A handler's context descends from one the client owns").

#### Scenario: A message whose handler context has ended

- **WHEN** the logger's subscription callback is handed a message with a context that has ended
- **THEN** the message is not stored and not counted in `total_messages`, `dropped_messages` counts it, and a Warn
  record names its subject
- **AND** the test that verifies this is `TestMessageLoggerCountsAndLogsADroppedMessage`

#### Scenario: Which messages arrive after Close has begun is not promised

- **WHEN** the NATS client's `Close` has begun
- **THEN** its handlers' contexts end; which messages arrive after that is not promised (ADR-112), and a composition
  root that stops the logger before closing its client drops none

Not covered by a test, and reviewed only:

- which messages reach the logger with an ended context during the NATS client's `Close` (the drop's signal is tested;
  its timing is not promised).

### Requirement: The logger is unhealthy while a subject has failed to subscribe

A subscribe that fails, with any error, SHALL NOT fail `Start`: the logger SHALL keep running and retry each failed
subject every 100 ms until it subscribes.

#### Scenario: Unhealthy after a failed subscribe, healthy after the retry succeeds

- **WHEN** the logger starts on a NATS client that is not yet connected, so every subscribe fails, and the client is
  then connected
- **THEN** while unconnected the statistics report the degraded state and the health check fails; once connected the
  retry subscribes, both clear, and a published message is stored
- **AND** the test that verifies this is `TestMessageLoggerRetriesSubscribeUntilConnected`

### Requirement: A failed subject is reported in stats and health

While any subject is unsubscribed, `/stats` SHALL report `subject_reconciliation_degraded` as true with
`subject_reconciliation_error` naming each subject and its last error, and the logger's health check SHALL return an
error naming those subjects, so that `IsHealthy` is false and `/readyz` answers not ready.

#### Scenario: A subject that failed to subscribe is named

- **WHEN** a subject has failed to subscribe
- **THEN** `/stats` reports `subject_reconciliation_degraded` as true with `subject_reconciliation_error` naming the
  subject and its last error, and the health check returns an error naming it
- **AND** the test `TestMessageLoggerRetriesSubscribeUntilConnected` verifies only that the statistics report degraded
  with a non-empty error and that `IsHealthy()` is false; that the error names each subject and its last error is
  reviewed from the code only

### Requirement: A change in the logger's health shows within one health interval

The base service runs its health check every 30 seconds, so each change in health SHALL show within one interval. The
first check, which runs before any subscribe, SHALL find a normal boot healthy.

#### Scenario: Healthy at the first check of a normal boot

- **WHEN** the logger starts with a connected NATS client
- **THEN** no subject is pending, so `/stats` does not report the logger degraded and the health check, which reads
  the same pending set, passes
- **AND** the test that verifies the statistics is `TestMessageLoggerMonitorsOnlyConfiguredSubjects`; no test runs the
  health check at the first interval of a normal boot, so that half is reviewed from the code only

### Requirement: The logger subscribes to a fixed subject set, covered ones once

`Start` SHALL compute the subject set once: the explicit `monitor_subjects` and, with `"*"`, the NATS, NATS-request and
JetStream port subjects of every component declaration the component registry holds, skipping `*`, `>` and `_INBOX`
subjects.

#### Scenario: Component subjects are discovered with "*"

- **WHEN** `monitor_subjects` holds `"*"` and the component registry holds an admitted component
- **THEN** the logger subscribes to that component's declared subjects and stores a message published on one
- **AND** the test that verifies this is `TestMessageLoggerDiscoversAdmittedComponentSubjects`

### Requirement: A subject another subject covers is not subscribed

After duplicates are removed, a subject that another subject in the set covers (`flowgraph.SubjectCovers`) SHALL NOT be
subscribed and SHALL be reported in `/stats` `subject_overlaps` as `broader`, `covered` and `resolution` `covered
subscription omitted`.

#### Scenario: A covered subject's message is stored once

- **WHEN** `monitor_subjects` holds a subject and one it covers, and a message is published on the covered one
- **THEN** the covered subject is not subscribed, `subject_overlaps` lists it, and the message is stored once
- **AND** the test that verifies this is `TestMessageLoggerCapturesCoveredSubjectOnce`

### Requirement: Every subject is covered by a subscribed one, and overlaps may capture twice

Every subject in the set SHALL be covered by at least one subscribed subject, and no subscribed subject SHALL cover
another. Two subscribed subjects that overlap without either covering the other MAY capture one message twice.

#### Scenario: Covered subjects are subscribed once

- **WHEN** a generated set of subjects is resolved
- **THEN** every subject is covered by a subscribed one and no subscribed subject covers another
- **AND** the tests that verify this are `TestPropCoveredSubjectsSubscribedOnce` and
  `TestResolveLoggerSubjectsOmitsCoveredSubjects`

### Requirement: A malformed monitored subject fails the logger's Start

`Start` SHALL check every subject of the set with `flowgraph.ValidSubject` before it removes duplicates or covered
subjects, before it starts the base service and before any NATS call. The grammar is stricter than NATS on a wildcard
inside a token (`a*`) and on form feed.

#### Scenario: Refused when a broader subject covers it

- **WHEN** `monitor_subjects` is `["a.>", "a.foo bar"]`
- **THEN** `Start` is refused, naming `a.foo bar`
- **AND** the test that verifies this is `TestMessageLoggerRefusesMalformedSubjectCoveredByBroader`

### Requirement: A refused malformed subject names its source and holds nothing

The first subject that fails SHALL refuse `Start` as invalid data, with an error naming the subject and its source:
`monitor_subjects`, or the component and port that declare it. A refused `Start` SHALL hold nothing, and the refusal
SHALL be the same whether or not the NATS client is connected.

#### Scenario: Refused while disconnected, holding nothing

- **WHEN** `Start` is given `a..b`, `a.foo bar`, `a.>.b`, `a*` or an empty subject over a client that is not connected
- **THEN** it returns an error naming the subject and `monitor_subjects`, and the base service is not started and no
  subscription is held
- **AND** the test that verifies this is `TestMessageLoggerRefusesMalformedSubject`

Not covered by a test: the error text that names the component and port of a malformed subject a component declares. It
is the same `flowgraph.ValidSubject` call as the `monitor_subjects` check; only its wording is untested.

### Requirement: Storage observability's construction refuses an unusable configuration

`NewStorageObservabilityService` SHALL refuse, as invalid data and naming the input: an unknown configuration key (keys
nested under `pressure_thresholds` included) or a key in another letter case, nil dependencies, a nil NATS client, a nil
metrics registry, an `interval` or `timeout` that does not parse or is not positive, a `timeout` above the `interval`,
and pressure thresholds that do not resolve. It SHALL do no I/O.

#### Scenario: A refused construction

- **WHEN** the constructor is given nil dependencies, a nil NATS client, a nil metrics registry, an interval or timeout
  that does not parse or is not positive, a timeout above the interval, thresholds that are inverted, out of range or
  carry an unparseable horizon, an unknown key, an unknown nested key or a key in another letter case
- **THEN** it returns an invalid-class error naming the input and no service
- **AND** the test that verifies this is `TestStorageObservabilityConstructionRefusals`

### Requirement: Storage observability's defaults have one home

Defaults SHALL have one home: an omitted `interval` is 1 minute, an omitted `timeout` is 15 seconds and omitted
thresholds are the storage report package's defaults.

#### Scenario: Omitted fields take the documented defaults

- **WHEN** the configuration is `{}`
- **THEN** the applied interval is 1 minute, the applied timeout is 15 seconds and the thresholds equal the storage
  report package's resolved defaults
- **AND** the test that verifies this is `TestStorageObservabilityConfig_OmittedFieldsTakeDocumentedDefaults`

### Requirement: Storage observability is registered and runs only when enabled

`RegisterAll` SHALL register the constructor under `storage-observability`, and `ResolveServiceConfigs` SHALL NOT add
the service: it runs only when the configuration enables it.

#### Scenario: The constructor is registered

- **WHEN** `RegisterAll` has filled a registry
- **THEN** the registry offers a constructor under `storage-observability`
- **AND** the test that verifies this is `TestStorageObservabilityService_IsRegistered`

`ResolveServiceConfigs` adds no `storage-observability` entry, so the service runs only when a configuration enables
it; the test that verifies this is `TestResolveServiceConfigsIsPureAndCanonical`.

### Requirement: Storage observability's Start bounds Start; Stop is the only stop

`StorageObservabilityService.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start`
and a `Start` after any `Stop` (`errs.ErrAlreadyStarted`), and a refused `Start` SHALL hold nothing. `Start` SHALL start
the base service, then the collection loop and the report-watch loop, and return nil.

#### Scenario: The lifecycle suite

- **WHEN** the service is run through the `lifecycle-suite` checks over a client that never connects
- **THEN** every check passes, including that a failed `Start` holds nothing and that ending `Start`'s context stops
  nothing
- **AND** the test that verifies this is `TestStorageObservabilityPassesTheLifecycleSuite`

### Requirement: Storage observability's Start does no I/O and does not fail on account state

`Start` SHALL do no I/O and SHALL NOT fail on account or bucket state: an account that cannot be read, or a report
bucket that cannot be acquired, SHALL be retried by the loops, each on its own schedule.

#### Scenario: Start succeeds with the account unreadable

- **WHEN** `Start` is given a service built over a client that never connects
- **THEN** `Start` returns nil, both loops report their retry warning, `Health` is healthy and says the storage report
  has not been read yet, and the route answers `synced` false
- **AND** the test that verifies this is `TestStorageObservabilityBootsWithoutAReachableAccount`

### Requirement: Ending the storage observability Start context stops nothing

Ending `Start`'s context after `Start` returned SHALL stop nothing: later collections still publish.

#### Scenario: Collection continues after the Start context ends

- **WHEN** the context given to `Start` is cancelled after `Start` returned and a stream is then created
- **THEN** the stream's row appears on the report route
- **AND** the test that verifies this is `TestStorageObservabilityKeepsCollectingAfterStartContextEnds`

### Requirement: Storage observability's Stop is the only stop and can be retried

`Stop(ctx)` SHALL refuse a nil context, refuse a concurrent `Stop` as transient, and return nil before `Start` or after
a `Stop` joined everything. On a started unstopped service, any non-nil `ctx` (live or ended) SHALL end both loops,
wait up to `ctx` for them, and initiate base-service stop, returning nil only once all three finish and `ctx` has not
ended; if `ctx` ended, `Stop` SHALL return `ctx`'s error and a later `Stop` SHALL wait again for anything unjoined.

#### Scenario: A failed Stop is retried

- **WHEN** the first `Stop` returns its context's error while the collection loop is held inside a log call
- **THEN** a second `Stop` has not returned while the loop is held, and after release the second and third `Stop`
  return nil
- **AND** the test that verifies this is `TestStorageObservabilityFailedStopIsRetried`

#### Scenario: A collection already inside the account listing

- **WHEN** `Stop` begins while a collection is already inside the account listing
- **THEN** how soon that collection sees `Stop` begin is not promised: it depends on nats.go

Not covered by a test, and reviewed only: a collection already inside the JetStream account listing when `Stop` begins
(no test holds a loop inside the listing), and the report bucket's lock, which `lazyReportBucket.resolve` holds while
the bucket is created or reconciled, so a slow server holds a second caller behind the first.

### Requirement: Storage observability answers reads before Start, while running and after Stop

`Health` and the report route SHALL answer before `Start`, while running and after `Stop`, from the last report read.

#### Scenario: Reads answer before Start, while running and after Stop

- **WHEN** the report route is read before `Start`, while running and after `Stop`
- **THEN** each read answers 200 with `report_only` true, and after `Stop` the health verdict is the base service's own
  with the last storage picture appended
- **AND** the test that verifies this is `TestStorageObservabilityRoutesAfterStop`

### Requirement: Storage pressure is reported and gates nothing

`StorageObservabilityService.Health` SHALL return the base service's `Healthy`, `Status` and sub-statuses unchanged for
every report, and SHALL only append the storage picture to the base message (joined with a semicolon, the base message
first when it is not empty). The service SHALL set no health check of its own.

#### Scenario: Health keeps the base verdict for any report

- **WHEN** a base status of any health, message and sub-statuses is combined with any snapshot and inventory
- **THEN** `Healthy`, `Status` and the sub-statuses equal the base's, and the message begins with the base message when
  that is not empty
- **AND** the tests that verify this are `TestPropStorageHealthKeepsTheBaseVerdict`,
  `TestStorageObservabilityHealth_CriticalPressureFailsNoGate`,
  `TestStorageObservabilityHealth_NeverCarriesANonHealthySubStatus` and
  `TestStorageObservabilityHealth_PreservesTheBaseVerdictsReason`

### Requirement: Storage pressure never makes the service unhealthy or not ready

A critical pressure state, an over-committed tier, a report not yet read and a failed collection SHALL NOT make the
service unhealthy, degraded or not ready.

#### Scenario: Critical pressure leaves readiness and health green

- **WHEN** a manager composes the service over a server holding a stream whose pressure is critical, and the report
  route has served that critical row
- **THEN** `/readyz` answers `READY` and `/health` answers 200 with the critical count in the service's message
- **AND** the test that verifies this is `TestStorageObservabilityCriticalPressureKeepsReadiness`

### Requirement: The storage health message names what an operator should look at

The health message SHALL name the pressure counts, up to five worst resources (own-bound findings before ones inherited
from the account tier, at equal severity), the over-committed or unknown-limit tiers, and the freshness of the last
collection.

#### Scenario: The message names what an operator should look at

- **WHEN** resources are not evaluated, a tier is over-committed, a collection failed or the report has not been read
- **THEN** the message says so, and a state inherited from the account tier names its tier and does not push an
  own-bound finding out of the five named resources
- **AND** the tests that verify this are `TestStorageObservabilityHealth_NamesUnevaluatedResources`,
  `TestStorageObservabilityHealth_ReportsAnOverCommittedTier`,
  `TestStorageObservabilityHealth_FailedCollectionIsReportedNotGated`,
  `TestStorageObservabilityHealth_ReportsWhenNothingHasBeenReadYet`,
  `TestInheritedPressure_HealthMessageNamesTheCeilingItCameFrom` and
  `TestInheritedPressure_DoesNotEvictOwnBoundFindingsFromTheHealthMessage`

### Requirement: The heartbeat service refuses an invalid configuration

`NewHeartbeatService` SHALL refuse, as invalid data and naming the input: an unknown configuration key or a key in
another letter case, nil dependencies, a nil service manager, and an `interval` that does not parse, is not positive or
is under 1 second. It SHALL look nothing up and do no I/O. An omitted or empty `interval` SHALL be 30 seconds.

#### Scenario: A refused construction

- **WHEN** the constructor is given nil dependencies, a nil service manager, a document that does not parse, an
  interval that does not parse, is zero, negative, 500 ms or 999 ms, an unknown key or a key in another letter case
- **THEN** it returns an invalid-class error naming the input and no service
- **AND** the test that verifies this is `TestHeartbeatConstructionRefusals`

#### Scenario: A miscased key beside the default

- **WHEN** a loaded document enables `heartbeat` with the config `{"Interval":"5s"}`, which the loader merges beside
  the default `{"interval":"30s"}`, and the service manager composes it
- **THEN** composition fails with an error containing `config key Interval must be written interval`, and the
  service manager holds no heartbeat
- **AND** the test that verifies this is `TestHeartbeatRefusesAMiscasedKeyBesideTheDefault`

Not covered by a test, and reviewed only: the heartbeat constructor's "looks nothing up" and "no I/O" (no test
observes it for I/O; the code makes none).

### Requirement: The heartbeat is registered and composed by the defaults

`RegisterAll` SHALL register the constructor under `heartbeat`, and a composition built from a loaded document that
names no services SHALL construct the heartbeat, because `config`'s defaults enable it, and no metrics forwarder.

#### Scenario: The constructor is registered and the defaults compose it

- **WHEN** `RegisterAll` has filled a registry, and separately a document with only a `platform` block is composed
- **THEN** the registry offers constructors under `heartbeat` and `metrics-forwarder`, each building its own type,
  and the composition holds a heartbeat and no metrics forwarder
- **AND** the tests that verify this are `TestHeartbeatAndMetricsForwarderAreRegistered` and
  `TestHeartbeatComposedFromTheConfigDefaults`

### Requirement: The heartbeat's Start bounds Start; Stop is the only stop

`HeartbeatService.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start` and a
`Start` after any `Stop` (`errs.ErrAlreadyStarted`), and a refused `Start` SHALL hold nothing. Ending `Start`'s context
after `Start` returned SHALL stop nothing.

#### Scenario: The lifecycle suite

- **WHEN** the service is run through the `lifecycle-suite` checks
- **THEN** every check passes, including that a failed `Start` holds nothing and that ending `Start`'s context stops
  nothing
- **AND** the test that verifies this is `TestHeartbeatPassesTheLifecycleSuite`

### Requirement: The heartbeat's Start needs the framework's component manager

`Start` SHALL look up the service named `component-manager` through the service manager it was built with and refuse,
naming `component-manager`, when there is none or it is not the framework's `*ComponentManager`; that manager SHALL need
to be composed, not started. Otherwise it SHALL start the base service, then the heartbeat loop, and return nil.

#### Scenario: Start refuses without the framework's component manager

- **WHEN** `Start` is called on a heartbeat whose service manager holds no `component-manager`, or holds a stand-in
  that is not a `*ComponentManager`
- **THEN** `Start` returns an error naming `component-manager`, the status stays stopped and no loop is held
- **AND** the test that verifies this is `TestHeartbeatStartRefusesWithoutTheComponentManager`

### Requirement: The heartbeat's Stop is the only stop

`Stop(ctx)` SHALL refuse a nil context, refuse a concurrent `Stop` as transient, and return nil before `Start` or after
a `Stop` joined everything. On a started unstopped service, any non-nil `ctx` (live or ended) SHALL end the loop, wait
up to `ctx` for it, and initiate base-service stop, returning nil only once both finish and `ctx` has not ended; if
`ctx` ended, `Stop` SHALL return `ctx`'s error and a later `Stop` SHALL wait again for anything unjoined.

#### Scenario: A failed Stop is retried

- **WHEN** the first `Stop` returns its context's error while the loop is held inside a log call
- **THEN** a second `Stop` has not returned while the loop is held, and after release a later `Stop` returns nil
- **AND** the test that verifies this is `TestHeartbeatFailedStopIsRetried`

### Requirement: The heartbeat logs system health at Start and every interval

The heartbeat service SHALL log one record, with the message `System heartbeat`, at level Info, once when it starts and
then once per `interval` until `Stop`, through the logger in its dependencies. No record SHALL be written between ticks.

#### Scenario: One record at Start and one per interval

- **WHEN** the heartbeat runs with intervals of 1 s, 3 s, the default and an empty value
- **THEN** one record is written at `Start`, none before the interval has passed, and one per interval after it, each
  carrying the uptime of its round; the default and the empty value both give 30 s
- **AND** the test that verifies this is `TestHeartbeatCadence`

### Requirement: The heartbeat record carries uptime, goroutines and component health

The record SHALL carry `uptime` (the base service's uptime rounded to the second, as a duration string), `goroutines`
(the process's goroutine count), `components_healthy` and `components_total` (how many of the component manager's
components report healthy, out of how many it holds).

#### Scenario: A record states component health at Info

- **WHEN** the heartbeat starts over a component manager holding two healthy components and one unhealthy one
- **THEN** exactly one record is written at Info, with `components_healthy` 2, `components_total` 3, `uptime` `0s` and
  a `goroutines` attribute
- **AND** the test that verifies this is `TestHeartbeatRecordsComponentHealth`

Not covered by a test, and reviewed only: the heartbeat's `goroutines` value (the test asserts the attribute exists,
not its value).

### Requirement: The metrics forwarder refuses an invalid configuration

`NewMetricsForwarderService` SHALL refuse, as invalid data and naming the input: an unknown configuration key or a key
in another letter case, nil dependencies, a nil NATS client, a nil metrics registry, and a `push_interval` that does not
parse or is not positive. It SHALL do no I/O. An omitted or empty `push_interval` SHALL be 5 seconds, and
`include_go_metrics` and `include_proc_metrics` SHALL default to false.

#### Scenario: A refused construction

- **WHEN** the constructor is given nil dependencies, a nil NATS client, a nil metrics registry, a document that does
  not parse, an interval with no unit, an unknown unit, a negative or zero value, an unknown key, or a key in another
  letter case (a flag key included)
- **THEN** it returns an invalid-class error naming the input and no service
- **AND** the test that verifies this is `TestMetricsForwarderConstructionRefusals`

#### Scenario: Omitted fields take the documented defaults

- **WHEN** the configuration is `{}`, absent or has an empty `push_interval`
- **THEN** the applied interval is 5 seconds and both include flags are false; set flags and intervals are applied as
  written
- **AND** the test that verifies this is `TestMetricsForwarderConstructionRefusals`

Not covered by a test, and reviewed only: the forwarder constructor's "no I/O" (no test observes it for I/O; the code
makes none).

### Requirement: The metrics forwarder is registered and runs only when enabled

`RegisterAll` SHALL register the constructor under `metrics-forwarder`, and `ResolveServiceConfigs` SHALL NOT add the
service: it runs only when the configuration enables it.

#### Scenario: The constructor is registered

- **WHEN** `RegisterAll` has filled a registry
- **THEN** the registry offers a constructor under `metrics-forwarder`, and `ResolveServiceConfigs` does not add the
  service
- **AND** the test that verifies the registration is `TestHeartbeatAndMetricsForwarderAreRegistered`

### Requirement: The forwarder's Start bounds Start; Stop is the only stop

`MetricsForwarder.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start` and a
`Start` after any `Stop` (`errs.ErrAlreadyStarted`), and a refused `Start` SHALL hold nothing. Otherwise it SHALL start
the base service, then the publish loop, and return nil; it SHALL do no I/O and SHALL NOT fail on account of the NATS
connection.

#### Scenario: The lifecycle suite

- **WHEN** the service is run through the `lifecycle-suite` checks
- **THEN** every check passes, including that a failed `Start` holds nothing and that ending `Start`'s context stops
  nothing
- **AND** the test that verifies this is `TestMetricsForwarderPassesTheLifecycleSuite`

### Requirement: Ending the forwarder's Start context stops nothing

Ending `Start`'s context after `Start` returned SHALL stop nothing: later rounds still publish.

#### Scenario: Publishing continues after the Start context ends

- **WHEN** the context given to `Start` is cancelled after `Start` returned and a counter is then raised
- **THEN** a later round publishes the raised value on the counter's subject
- **AND** the test that verifies this is `TestMetricsForwarderKeepsPublishingAfterStartContextEnds`

### Requirement: The forwarder's Stop is the only stop

`Stop(ctx)` SHALL behave as the heartbeat's does: it ends the loop, waits for it and stops the base service; if its
context ends first it returns that error and the next `Stop` waits again.

#### Scenario: A failed Stop is retried

- **WHEN** the first `Stop` returns its context's error while the loop is held inside a log call
- **THEN** a second `Stop` has not returned while the loop is held, and after release a later `Stop` returns nil
- **AND** the test that verifies this is `TestMetricsForwarderFailedStopIsRetried`

### Requirement: The forwarder records its status

The forwarder SHALL record its state on `semengine_service_status{service="metrics-forwarder"}`: stopped once built,
running after `Start` and stopped after `Stop`.

#### Scenario: The status is recorded

- **WHEN** the forwarder is built, started and stopped
- **THEN** `semengine_service_status{service="metrics-forwarder"}` reads 0, 2 and 0
- **AND** the test that verifies this is `TestMetricsForwarderReportsItsStatus`

### Requirement: The metrics forwarder publishes every sample and counts its drops

At `Start` and then every `push_interval`, the forwarder SHALL gather the metrics registry it was given and publish, for
each sample of each family, one JSON object with the fields `timestamp`, `name`, `component`, `type`, `value` and
`labels` on the subject `metrics.<component>.<name>`, through the NATS client's JetStream publish under its run context.

#### Scenario: One round per interval

- **WHEN** the forwarder runs with a `push_interval` of 100 ms over a client that never connects, for 350 ms
- **THEN** the probe counter's subject is attempted four times: once at `Start` and once per tick
- **AND** the test that verifies this is `TestMetricsForwarderCadence`

#### Scenario: Each sample is published with its subject, type, value and labels

- **WHEN** a counter labelled `component=probe` with two routes and an unlabelled gauge are registered and the
  forwarder starts over a real server with a stream on `metrics.>`
- **THEN** the stream holds the two route samples on `metrics.probe.probe_requests_total` and the gauge on
  `metrics.system.probe_free_bytes`, each carrying exactly the six payload fields, the type and value, the labels as
  set (`{}` for the gauge) and a timestamp between the call to `Start` and the read
- **AND** the test that verifies this is `TestMetricsForwarderPublishesEachSample`

### Requirement: The forwarder maps a sample to its fields

`component` SHALL be the sample's `component` label, else `system`. `type` SHALL be the family's type in lower case,
`untyped` when absent or of another kind. `value` SHALL be the counter, gauge or untyped value, or the sample count of a
histogram or summary. `labels` SHALL be an object, `{}` when the sample has none. The samples of one round SHALL share
one timestamp in Unix milliseconds.

#### Scenario: Histogram, summary and untyped samples

- **WHEN** samples of a histogram, a summary and an untyped family are mapped
- **THEN** each `value` is the sample count (histogram, summary) or the untyped value, and a family of another kind has
  `type` `untyped`
- **AND** the tests that verify this are `TestMetricSamples*` in `service/metrics_forwarder_samples_test.go`

Not covered by a test, and reviewed only: a label value spliced into a subject, whose publish outcome is counted like
any other and is not tested. The sample mapping, including a histogram's and a summary's sample count and the `untyped`
fallback, is covered by `TestMetricSamples*` in `service/metrics_forwarder_samples_test.go`.

### Requirement: The include flags select the families

Families named `go_*` SHALL be left out unless `include_go_metrics` is true, and families named `process_*` unless
`include_proc_metrics` is true.

#### Scenario: The include flags select the families

- **WHEN** a `go_` counter, a `process_` counter and a plain counter are registered and the flags are varied
- **THEN** the plain counter is always attempted, the `go_` counter only with `include_go_metrics`, and the
  `process_` counter only with `include_proc_metrics`
- **AND** the test that verifies this is `TestMetricsForwarderIncludeFlagsReachThePublisher`

### Requirement: The forwarder counts its drops and keeps going

A sample that does not encode or does not publish SHALL increment
`semengine_errors_total{service="metrics-forwarder",type="metrics_publish"}`; a gather that fails SHALL increment
`type="metrics_gather"` and skip that round; each SHALL be logged at Debug, and the loop SHALL go on.

#### Scenario: A failed publish is counted and the loop goes on

- **WHEN** every publish fails over a client that never connects
- **THEN** each failed publish is counted once on `metrics_publish` and logged at Debug naming its subject, later
  rounds still attempt the subject, and nothing is counted on `metrics_gather`
- **AND** the test that verifies this is `TestMetricsForwarderPublishFailureIsCounted`

#### Scenario: A failed gather is counted and skips the round

- **WHEN** a collector that reports an invalid metric is registered on the registry
- **THEN** each round's failed gather is logged and counted once on `metrics_gather`, nothing is published, and
  nothing is counted on `metrics_publish`
- **AND** the test that verifies this is `TestMetricsForwarderGatherFailureIsCounted`

#### Scenario: A sample that does not encode is counted and the round goes on

- **WHEN** a gauge holding NaN sorts before a counter in the same round
- **THEN** the counter is delivered, the NaN sample is not, and the failure is counted once on `metrics_publish`
- **AND** the test that verifies this is `TestMetricsForwarderCountsAnUnencodableSample`

### Requirement: The forwarder creates no stream

The forwarder SHALL create no stream: the framework's `METRICS` stream over `metrics.>`, declared in `config`, is
provisioned by the composition (`config.StreamsManager.EnsureStreams`).

#### Scenario: The METRICS stream comes from the composition

- **WHEN** the forwarder runs
- **THEN** it creates no stream; the `METRICS` stream over `metrics.>` is provisioned by the composition through
  `config.StreamsManager.EnsureStreams`

### Requirement: The log forwarder refuses an invalid configuration

`NewLogForwarderService` SHALL refuse, as invalid data and naming the input: nil dependencies, a document that does not
parse or holds more than one JSON value, an unknown configuration key or a key in another letter case, and a
`min_level` other than `DEBUG`, `INFO`, `WARN` or `ERROR` after it is trimmed and upper-cased. It SHALL NOT require a
NATS client and SHALL do no I/O.

#### Scenario: A refused construction

- **WHEN** the constructor is given nil dependencies, `{"min_level":`, two JSON values, `{"min_level":"TRACE"}`,
  `{"min_level":"INVALID"}`, `{"min_levl":"debug"}`, `{"Min_Level":"debug"}` or `{"Exclude_Sources":["a"]}`
- **THEN** it returns an invalid-class error naming the input and no service
- **AND** the test that verifies this is `TestLogForwarderConstructionRefusals`

### Requirement: The log forwarder's configuration has defaults and a normalised exclusion list

An empty, whitespace-only or `null` log forwarder configuration, and an omitted or empty `min_level`, SHALL give
`INFO`. Its exclusion list SHALL be the configured `exclude_sources`, each trimmed, with empty entries dropped and
duplicates removed in first-seen order, and nothing added.

#### Scenario: Defaults and normalisation

- **WHEN** the policy resolves `{}`, `{"exclude_sources":[]}`, a lower-case and an upper-case level, and a list
  with repeated or padded entries
- **THEN** the level defaults to `INFO`, the list is a non-nil slice holding the configured entries once each, and no
  entry is added
- **AND** whitespace-only input, an explicit empty level and a padded level (`" warn "`) give the defaults or the
  trimmed level, as `TestResolveOwnsDefaultsNormalizationAndValidation` and the "padded level" row of
  `TestLogForwarderSaysItForwardsNothing` check
- **AND** the tests that verify this are `TestResolveOwnsDefaultsNormalizationAndValidation` and
  `TestValidateLevelAcceptsOnlyTheFourUpperCaseLevels`

### Requirement: The log forwarder is registered and runs only when enabled

`RegisterAll` SHALL register the log forwarder's constructor under `log-forwarder`, and `ResolveServiceConfigs` SHALL
NOT add it: the service runs only when the configuration enables it.

#### Scenario: The constructor is registered and runs only when enabled

- **WHEN** `RegisterAll` has filled a registry, and separately a document enabling `log-forwarder` and one naming no
  services are composed
- **THEN** the registry offers a constructor under `log-forwarder` that builds a `*LogForwarder`, the first
  composition holds a log forwarder and the second holds none
- **AND** the tests that verify this are `TestLogForwarderIsRegistered` and `TestLogForwarderComposedWhenEnabled`

### Requirement: The log forwarder's Start bounds Start and Stop is the only stop

`LogForwarder.Start(ctx)` SHALL refuse a nil context, a context that has already ended, a second `Start` and a
`Start` after any `Stop` (`errs.ErrAlreadyStarted`), and a refused `Start` SHALL hold nothing and write no record.
Otherwise it SHALL start its base service and return nil; it SHALL start no goroutine of its own. Ending `Start`'s
context after `Start` returned SHALL stop nothing.

#### Scenario: The lifecycle suite

- **WHEN** the service is run through the `lifecycle-suite` checks
- **THEN** every check passes, including that a failed `Start` holds nothing and that ending `Start`'s context stops
  nothing
- **AND** the test that verifies this is `TestLogForwarderPassesTheLifecycleSuite`

### Requirement: The log forwarder's Stop is the base service's

`LogForwarder.Stop(ctx)` SHALL be the base service's: it SHALL refuse a nil context, initiate base-service teardown for
any non-nil context on a started forwarder (returning `ctx`'s error when `ctx` ends first or had already ended, and nil
once the base service has stopped under a live context), and return nil on any subsequent `Stop` once stopped.

#### Scenario: Stop under a nil, an ended and a live context

- **WHEN** a started log forwarder's `Stop` is called with a nil context, then an ended one, then a live one twice
- **THEN** the nil context is refused, the ended one begins teardown and returns its error, and both live calls return
  nil

### Requirement: The log forwarder forwards nothing and says so

The log forwarder SHALL publish nothing, subscribe to nothing and hold no NATS connection: no log handler in this
module publishes logs to NATS. When it starts it SHALL write one record at level Warn, and SHALL write no other record
while it runs.

#### Scenario: The record states the applied configuration

- **WHEN** the service is built from `{"min_level":"warn","exclude_sources":[" a ","a","","b"]}` and started, then
  stopped, then started again
- **THEN** exactly one record is written, at Warn, with `min_level` `WARN` and `exclude_sources` `["a","b"]`, and the
  second `Start` is refused
- **AND** the test that verifies this is `TestLogForwarderSaysItForwardsNothing`

### Requirement: The log forwarder's start record names the applied configuration

The log forwarder's start record SHALL be written through the logger in its dependencies (`slog.Default()` when none
is given) carrying `service` set to `log-forwarder`, with the message `log-forwarder forwards nothing: no log handler in
this module publishes logs to NATS` and the attributes `service` (`log-forwarder`, once), `min_level` (the resolved
level's name) and `exclude_sources` (the resolved list, `[]` when empty).

#### Scenario: An empty exclusion list in the record

- **WHEN** the service is built from `{}` and started
- **THEN** its one record carries `service` `log-forwarder` once, `min_level` `INFO` and `exclude_sources` `[]`

### Requirement: The log forwarder records its status

The log forwarder SHALL record its status on the injected metrics registry as
`semengine_service_status{service="log-forwarder"}`, as every service built on `BaseService` does.

#### Scenario: The status is recorded

- **WHEN** the service is built with a metrics registry, started and stopped
- **THEN** `semengine_service_status{service="log-forwarder"}` reads 0, then 2, then 0
- **AND** the test that verifies this is `TestLogForwarderReportsItsStatus`

### Requirement: The service package reaches no agentic package

`service` SHALL NOT import, directly or through its dependencies, any package of the agentic domain: no import path
with an element named `agentic` or beginning `agentic-`. SemStreams' `service/milestone_service.go`, the pin's only
`service` to `agentic` edge, is not ported (SETUP 03B design D4a, #30). A sensitivity test SHALL require the contract
test's failure for a temporary module whose `service` package reaches such a path.

#### Scenario: Dependency listing

- **WHEN** a contract test lists the dependencies of `./service`
- **THEN** no listed path has an `agentic` element
- **AND** the tests that verify this are `TestServiceReachesNoAgenticPackage` and
  `TestServiceReachesNoAgenticPackageSensitivity`

### Requirement: A platform the configuration manager did not set is refused

`NewComponentManager` SHALL refuse a `deps.Platform` with either field set that differs from the (`platform.org`,
`platform.id`) of the configuration `deps.Manager` holds, or that is given while `deps.Manager` has no successful
`Start`. Each refusal SHALL be classified invalid and come before any component factory runs; `ConfigureFromServices`
SHALL return it and compose nothing. A `deps.Platform` with both fields empty SHALL NOT be refused for either reason.

#### Scenario: The configuration manager has not started

- **WHEN** `deps.Manager` was never started, and `deps.Platform` names the pair its configuration declares
- **THEN** `NewComponentManager` returns an invalid error naming `config.Manager.Start`, since until then the
  configuration holds the declared platform ID, and no component factory has run
- **AND** the test that verifies this is `TestComponentManagerRefusesAPlatformBeforeTheConfigManagerStarts`

#### Scenario: The declared platform ID is passed after a mint

- **WHEN** a started `config.Manager` minted `s-<hex>` from the declared `s`, and `deps.Platform` names `s`
- **THEN** `ConfigureFromServices` returns an invalid error naming both pairs, no component factory has run, and
  nothing is composed
- **AND** the test that verifies this is `TestComponentManagerRefusesAPlatformOtherThanTheEstablishedOne`

#### Scenario: Another org is passed

- **WHEN** `deps.Platform` names the minted `s-<hex>` under another org
- **THEN** it is refused the same way
- **AND** the test that verifies this is `TestComponentManagerRefusesAPlatformOtherThanTheEstablishedOne`

#### Scenario: Half of the pair is passed

- **WHEN** `deps.Platform` sets only `Org`, or only `Platform`, to the effective value
- **THEN** it is refused the same way
- **AND** the test that verifies this is `TestComponentManagerRefusesAPlatformOtherThanTheEstablishedOne`

#### Scenario: The established platform is passed

- **WHEN** `deps.Platform` is built from that manager's `GetConfig().Get()` after `Start`
- **THEN** the component manager is constructed
- **AND** the test that verifies this is `TestComponentManagerRefusesAPlatformOtherThanTheEstablishedOne`

#### Scenario: No platform is passed

- **WHEN** `deps.Platform` has both fields empty
- **THEN** the component manager is not refused for this reason; a component that needs a platform refuses it when
  it is built
- **AND** the test that verifies this is `TestComponentManagerRefusesAPlatformOtherThanTheEstablishedOne`

### Requirement: The max-delivery observer is registered and composed by default

`RegisterAll` SHALL register `NewMaxDeliveryObserverService` under `max-delivery-observer`, and `ResolveServiceConfigs`
SHALL add `max-delivery-observer`, enabled with the configuration `{}`, to every configuration that does not name it. A
configuration that sets it `"enabled": false` SHALL compose no observer.

#### Scenario: The defaults compose it

- **WHEN** `RegisterAll` has filled a registry and `ConfigureFromServices` composes a configuration with no `services`
  section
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

- **WHEN** the service is run through the `lifecycle-suite` checks, its failing factory building it on a closed
  client, whose `Start` is refused at once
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

### Requirement: Services are built from the boot configuration the caller captured

When `deps.BootConfig` is set, `NewComponentManager` SHALL take the components, security settings, model registry and
streams, and `NewMetrics` the security settings, from a copy of it, and neither SHALL take them from `deps.Manager`.
`deps.Manager` SHALL stay the manager `/health` and `/services` read. When `deps.BootConfig` is nil, both SHALL read the
configuration `deps.Manager` holds.

#### Scenario: A stored edit after the capture

- **WHEN** a started configuration manager's configuration is captured, a component's stored settings are then changed,
  and `ConfigureFromServices` is called with the capture as `deps.BootConfig`
- **THEN** the component's factory receives the captured settings, and the configuration manager holds the changed ones
- **AND** the test that verifies this is `TestBootConfigKeepsAStoredEditOutOfTheBoot`

#### Scenario: The same edit without a capture passed

- **WHEN** the same steps run with `deps.BootConfig` nil
- **THEN** the component's factory receives the changed settings
- **AND** the test that verifies this is `TestBootConfigKeepsAStoredEditOutOfTheBoot`

#### Scenario: The service list still follows the stored configuration

- **WHEN** a service's settings change in the configuration manager after services were composed with a `deps.BootConfig`
- **THEN** `/services` reports the change under `pending_service_changes`
- **AND** the test that verifies this is `TestBootConfigLeavesServiceListLive`

#### Scenario: The metrics server's TLS settings

- **WHEN** `NewMetrics` is given a `deps.BootConfig` whose security settings differ from the configuration manager's
- **THEN** the metrics server uses those of `deps.BootConfig`
- **AND** the test that verifies this is `TestMetricsTakesSecurityFromBootConfig`

#### Scenario: The caller edits its value afterwards

- **WHEN** the caller changes the value it passed as `deps.BootConfig` after `ConfigureFromServices` returned
- **THEN** the component manager's configuration does not change
- **AND** the test that verifies this is `TestBootConfigIsCopied`

### Requirement: A boot configuration that is foreign or invalid is refused

`NewComponentManager` SHALL refuse a `deps.BootConfig` whose (`platform.org`, `platform.id`) differs from that of the
configuration `deps.Manager` holds, whether or not `deps.Platform` is set, with an invalid error naming both pairs. It
SHALL refuse one that `config.Config.Validate` refuses or that cannot be copied, naming the cause. Each refusal SHALL come
before any component factory runs, and `ConfigureFromServices` SHALL return it and compose nothing.

#### Scenario: Another platform

- **WHEN** `deps.BootConfig` names the declared platform ID after `Start` minted another, or another org, with
  `deps.Platform` set to the manager's pair and with it empty
- **THEN** `ConfigureFromServices` returns an invalid error naming both pairs, and no component factory has run
- **AND** the test that verifies this is `TestComponentManagerRefusesAForeignBootConfig`

#### Scenario: An invalid configuration

- **WHEN** `deps.BootConfig` holds a component with no factory name, or a component whose settings are malformed JSON
- **THEN** `ConfigureFromServices` returns an error naming the cause, and no component factory has run
- **AND** the test that verifies this is `TestComponentManagerRefusesAnInvalidBootConfig`
