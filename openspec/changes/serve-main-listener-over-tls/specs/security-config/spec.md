# Delta: security-config

## RENAMED Requirements

- FROM: `### Requirement: Nothing in SemEngine fills Dependencies.Security yet`
- TO: `### Requirement: The component manager fills Dependencies.Security`

## MODIFIED Requirements

### Requirement: The component manager fills Dependencies.Security

The component manager SHALL give every component it builds the boot configuration's `security` block as the field
`Security` of its `component.Dependencies`. Code that builds a `Dependencies` itself sets the field itself. The zero
value SHALL leave server TLS off, so a server built from it serves plain HTTP.

#### Scenario: A composed component

- **WHEN** the component manager builds a component from a boot configuration whose `security` block enables server TLS
- **THEN** the `Security` its factory receives equals that block

#### Scenario: The zero value

- **WHEN** `metric.NewServer` is given the zero `security.Config`
- **THEN** the started server serves plain HTTP

## ADDED Requirements

### Requirement: Client certificates need a CA to check them

With server TLS and server mTLS enabled and `client_ca_files` empty, a server SHALL refuse to start, with an
invalid-class error naming `client_ca_files`, unless `client_cert_optional` is true and `allowed_client_cns` is empty.
This holds for the main HTTP listener, the metrics server and the websocket output.

#### Scenario: Required certificates and no CA

- **WHEN** the metrics server is started with server TLS and mTLS enabled and no `client_ca_files`
- **THEN** `Start` returns an error naming `client_ca_files`, and serves nothing

#### Scenario: Required certificates and no CA on the main listener

- **WHEN** `StartAll` runs with the same block
- **THEN** it returns an error naming `client_ca_files`, and the main listener is not bound

#### Scenario: Optional certificates and no CA

- **WHEN** the same document sets `client_cert_optional` to true and no `allowed_client_cns`
- **THEN** the server starts and serves a client presenting no certificate
