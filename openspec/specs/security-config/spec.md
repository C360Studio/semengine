# security-config Specification

## Purpose

`pkg/security` holds the TLS settings a deployment gives SemEngine: server TLS, client TLS, mutual TLS (both sides
present a certificate) and ACME (automatic certificates). This capability states what a product building on SemEngine
can rely on: how a component receives those settings, what the servers that apply them (the main HTTP listener, the
metrics server and the websocket output) do with them, and which settings are refused because no SemEngine code applies
them yet.

## Requirements

### Requirement: A product receives the security configuration through component.Dependencies

`pkg/security` SHALL offer products seven configuration types, `Config`, `TLSConfig`, `ServerTLSConfig`,
`ClientTLSConfig`, `ServerMTLSConfig`, `ClientMTLSConfig` and `ACMEConfig`, with the JSON keys of the document that
`TestConfigDecodesEveryKey` decodes (`pkg/security/config_test.go`). A component factory SHALL receive them, unchanged,
as the field `Security` of the `component.Dependencies` it is called with.

#### Scenario: Every setting arrives unchanged

- **WHEN** a product's `component.Factory` is called with a `component.Dependencies` whose `Security` was decoded from
  the document that sets every key
- **THEN** the `Security` the factory receives equals the value that document describes, field for field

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

### Requirement: Server mTLS requires a client certificate unless optional

With server mTLS on, the server SHALL require a client certificate unless `client_cert_optional` is true.

#### Scenario: A product builds a server from the configuration it was given

- **WHEN** a product's `component.Factory` is called with a `component.Dependencies` whose `Security` was decoded from
  a document enabling server TLS and server mTLS, and passes it to `metric.NewServer`
- **THEN** the started server completes a TLS handshake only with a client presenting a certificate the configured
  client CA signed, and answers that client's request

### Requirement: Optional client certificates do not bypass a CN allowlist

`client_cert_optional` admits a client with no certificate only when `allowed_client_cns` is empty: a server with a CN
allowlist SHALL refuse every client whose certificate does not carry an allowed CN, including a client presenting
none.

#### Scenario: Client certificates made optional

- **WHEN** a document enabling server TLS and server mTLS also sets `client_cert_optional` to true, and sets no
  `allowed_client_cns`
- **THEN** a client presenting no certificate is served

#### Scenario: Optional client certificates under a CN allowlist

- **WHEN** a document enabling server TLS and server mTLS sets `client_cert_optional` to true and
  `allowed_client_cns` to a nonempty list
- **THEN** a client presenting no certificate is refused

### Requirement: The metrics server applies the server TLS block

`metric.NewServer` SHALL apply `TLS.Server` of the `security.Config` it is given. With `enabled` false it SHALL serve
plain HTTP, SHALL refuse at `Start` server mTLS enabled, and reads no other server setting. With `enabled` true it
SHALL serve TLS from `cert_file` and `key_file` at `min_version` or above, and `Start` SHALL refuse a `min_version`
other than empty, `1.2` or `1.3`.

#### Scenario: mTLS without TLS

- **WHEN** a server is started with server mTLS enabled and server TLS disabled
- **THEN** `Start` returns an error and serves nothing

#### Scenario: A misspelled TLS version

- **WHEN** a server is started with server TLS enabled and `min_version` `"1.4"`
- **THEN** `Start` returns an error naming `min_version`, and serves nothing

### Requirement: Settings no SemEngine code applies yet are refused

Until SemEngine ports its ACME loaders, the loaders that build a TLS configuration from these types SHALL refuse
(for the server loader, only when server TLS is enabled), with an invalid-class error naming the key, a `mode`
other than empty or `manual` and an `acme` block with `enabled` true, and `metric.NewServer`'s `Start` SHALL then
return an error naming the key and serve nothing.

#### Scenario: ACME mode on the metrics server

- **WHEN** a server is started with server TLS enabled and `mode` `"acme"`
- **THEN** `Start` returns an error naming `mode`, and serves nothing

### Requirement: Client certificates need a CA to check them

With server TLS and mTLS enabled, if a certificate is required by policy or by a nonempty CN list and
`client_ca_files` is empty, the loader SHALL return an invalid-class error naming `client_ca_files`. The main listener,
metrics and websocket SHALL each fail to start with an error naming that key.

#### Scenario: The loader's refusal

- **WHEN** the block is loaded with server TLS and mTLS enabled and no `client_ca_files`, once with
  `client_cert_optional` false, and once with it true and a name in `allowed_client_cns`
- **THEN** each load returns an invalid-class error naming `client_ca_files`

#### Scenario: Required certificates and no CA

- **WHEN** the metrics server and the websocket output are each started with server TLS and mTLS enabled,
  `client_cert_optional` false and no `client_ca_files`
- **THEN** each `Start` returns an error naming `client_ca_files`, and serves nothing

#### Scenario: Required certificates and no CA on the main listener

- **WHEN** `StartAll` runs with the same block
- **THEN** it returns an error naming `client_ca_files`, and the main listener is not bound

#### Scenario: Optional certificates and no CA

- **WHEN** the same document sets `client_cert_optional` to true and no `allowed_client_cns`
- **THEN** the server starts and serves a client presenting no certificate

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
