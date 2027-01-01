# Delta: service-lifecycle

## MODIFIED Requirements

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
