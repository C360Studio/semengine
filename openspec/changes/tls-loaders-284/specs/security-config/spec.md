# Delta: security-config

## ADDED Requirements

### Requirement: A product can apply the server TLS settings to its own server

`pkg/tlsutil` SHALL offer products `LoadServerTLSConfig`, which builds a `*tls.Config` from a `ServerTLSConfig` and
accepts and refuses what the engine's own servers do. With server TLS and server mTLS both off it SHALL return nil and no
error, which means plain HTTP.

#### Scenario: A product's own server

- **WHEN** a product's component serves HTTP with the configuration `LoadServerTLSConfig` builds from its
  `Dependencies.Security`, with server TLS and server mTLS enabled
- **THEN** a client with no certificate is refused, and a client whose certificate the configured client CA signed is
  served

#### Scenario: Server TLS off in a product's server

- **WHEN** a product passes `LoadServerTLSConfig` the zero `ServerTLSConfig`
- **THEN** it returns nil and no error

#### Scenario: mTLS without TLS in a product's server

- **WHEN** a product passes `LoadServerTLSConfig` a block with server mTLS enabled and server TLS disabled
- **THEN** it returns an invalid-class error

### Requirement: A product can apply the client TLS settings to its own client

`pkg/tlsutil` SHALL offer products `LoadClientTLSConfig`, which builds a `*tls.Config` from a `ClientTLSConfig`. It SHALL
trust the system's CAs and those in `ca_files`, and SHALL present the `mtls` key pair when client mTLS is enabled.

#### Scenario: A product's own client

- **WHEN** a product connects to a server that requires a client certificate, with the configuration
  `LoadClientTLSConfig` builds from a client block that names the server's CA and a client key pair
- **THEN** the request is answered

#### Scenario: A server whose CA is not named

- **WHEN** the same client block names no `ca_files`, and the system does not trust the server's CA
- **THEN** the request fails

## MODIFIED Requirements

### Requirement: Settings no SemEngine code applies yet are refused

Until SemEngine ports its ACME loaders, the loaders that build a TLS configuration from these types SHALL refuse
(for the server loader, only when server TLS is enabled), with an invalid-class error naming the key, a `mode`
other than empty or `manual` and an `acme` block with `enabled` true, and `metric.NewServer`'s `Start` SHALL then
return an error naming the key and serve nothing.

#### Scenario: ACME mode on the metrics server

- **WHEN** a server is started with server TLS enabled and `mode` `"acme"`
- **THEN** `Start` returns an error naming `mode`, and serves nothing
