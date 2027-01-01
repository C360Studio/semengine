# Delta: security-config

## ADDED Requirements

### Requirement: A product can apply the server TLS settings to its own server

`pkg/tlsutil` SHALL offer products `LoadServerTLSConfig`, which builds a `*tls.Config` from a `ServerTLSConfig` and
accepts and refuses what the engine's own servers do. With server TLS and server mTLS both off it SHALL return nil and no
error, which means plain HTTP.

#### Scenario: A product's own server

- **WHEN** a product's component serves HTTP with the configuration `LoadServerTLSConfig` builds from its
  `Dependencies.Security`, with server TLS and server mTLS enabled, a client CA configured,
  `client_cert_optional` false and `allowed_client_cns` empty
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
add the CAs in `ca_files` to the system pool, starting with an empty pool if the system pool is unavailable.
With client mTLS enabled it SHALL load the `mtls` certificate and key into the returned configuration.

#### Scenario: A product's own client

- **WHEN** a product connects to a server that requires a client certificate, with the configuration
  `LoadClientTLSConfig` builds from a client block with mTLS enabled, `insecure_skip_verify` false,
  the server's CA in `ca_files` and a client key pair the server accepts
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
