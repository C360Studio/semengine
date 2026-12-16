# Delta: service-lifecycle

## ADDED Requirements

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
