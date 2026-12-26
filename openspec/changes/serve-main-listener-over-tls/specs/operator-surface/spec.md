# Delta: operator-surface

## ADDED Requirements

### Requirement: The main listener applies the server TLS block

With `security.tls.server` enabled, the main listener SHALL serve every route, before and after the commit, over TLS
only, and SHALL require a client certificate where the block does. Otherwise it SHALL serve plain HTTP. The block is
`Dependencies.BootConfig`'s, or the configuration manager's when that is nil.

#### Scenario: TLS without client certificates

- **WHEN** `/healthz`, `/readyz`, `/docs` and a component's route are requested after boot with TLS enabled
- **THEN** each answers over `https` as it does over `http` with TLS off, and each answers 400 over `http`

#### Scenario: A client certificate is required

- **WHEN** the same routes are requested with server mTLS on and `client_cert_optional` false
- **THEN** a client presenting a certificate the configured CA signed is answered, and one presenting none is refused
  in the handshake, before any middleware runs

#### Scenario: A list of client names

- **WHEN** the same routes are requested with `allowed_client_cns` set
- **THEN** a client whose certificate the configured CA signed is answered when its name is on the list, and refused in
  the handshake when it is not

#### Scenario: Where the block comes from

- **WHEN** `BootConfig` enables TLS and the configuration manager's block does not, and then `BootConfig` is nil and the
  configuration manager's block enables it
- **THEN** the main listener serves TLS in both

#### Scenario: Probes with a client certificate and no health listener

- **WHEN** no health listener is open, a client certificate is required, and a client presenting a trusted one requests
  `/healthz` and `/readyz` on the main listener before boot commits and after a healthy commit
- **THEN** `/healthz` answers 200 both times, `/readyz` answers 503 before and 200 after, and a client presenting no
  certificate is refused both times

#### Scenario: No block

- **WHEN** a manager starts with no `security` block
- **THEN** its main listener answers over `http`

### Requirement: A server TLS block that cannot be applied fails the start

`StartAll` SHALL load `security.tls.server` before it binds the main listener. When the block cannot be applied it
SHALL return an error naming the main listener and `security.tls.server`, with the main and metrics listeners unbound
and no service started.

#### Scenario: The block is refused

- **WHEN** `StartAll` runs with a certificate file removed after validation, a certificate that is not PEM, a key of
  another certificate, a client CA file that is absent or not PEM, `mode` `acme` with the block enabled, or `mtls`
  enabled while the block is not
- **THEN** it returns that error, the main and metrics ports can be bound by another process, and no service started

## MODIFIED Requirements

### Requirement: /openapi.json documents the mounted routes

`/openapi.json` SHALL answer an OpenAPI 3.0.0 document whose `info` is `server_info` (defaults `SemEngine API`,
`SemEngine framework API`, `0.0.0`), whose one server URL is `http://localhost:<http_port>`, or `/` when `http_host` is
set or the main listener serves TLS, whose paths are each `HTTPHandler` service's paths under its prefix, and whose
component schemas are those of every registered spec's request and response types.

#### Scenario: A mounted service's routes

- **WHEN** a manager composes a service named `widgets` whose spec has the path `/items`, and `/openapi.json` is
  requested after boot
- **THEN** the body parses as JSON, its `openapi` is `3.0.0`, and its paths include `/widgets/items`
- **AND** the test that verifies this is `TestOpenAPIDocumentListsMountedRoutes`

#### Scenario: The server URL

- **WHEN** the document is generated with `http_host` empty, and with it set to `127.0.0.1`
- **THEN** its server URL is `http://localhost:<http_port>` in the first and `/` in the second
- **AND** the test that verifies this is `TestOpenAPIServerURLFollowsHTTPHost`

#### Scenario: The server URL under TLS

- **WHEN** the document is generated with `http_host` empty and `security.tls.server` enabled
- **THEN** its server URL is `/`

### Requirement: A dedicated health listener serves the probes over plain HTTP

`StartHealthListener(ctx, port)` SHALL do nothing and return nil for port 0. Otherwise it SHALL bind `:port` before
it returns, or return the bind error, and serve `/health`, `/healthz` and `/readyz` with the main listener's answers,
over plain HTTP whatever `security.tls.server` says, until `StopAll`, whether or not `StartAll` ran. `ctx` SHALL bound
the bind only: ending it later SHALL stop nothing and end no request's context. A second call, or a call after
`StopAll` began, SHALL be refused.

#### Scenario: Health listener

- **WHEN** `StartHealthListener` binds a port and `/healthz` is requested on it
- **THEN** it answers 200 with `OK`, and after `StopAll` a second `StartHealthListener` is refused
- **AND** the tests that verify this are `TestStartHealthListener_BindsHealthAndHealthz` and
  `TestHealthListenerCannotRebindAfterCompletedStop`

#### Scenario: The start context ends

- **WHEN** the context given to `StartHealthListener` is cancelled after it returned
- **THEN** `/healthz` on the health listener answers 200 with `OK`, and the context the server gives a new connection
  has not ended
- **AND** the test that verifies this is `TestHealthListenerRequestContextOutlivesStartContext`

#### Scenario: Readiness while client certificates are required

- **WHEN** `/readyz` is requested over `http` on the health listener before `StartAll` and after boot committed, with
  server mTLS requiring a client certificate
- **THEN** it answers 503 with `NOT READY` before and 200 with `READY` after, without a client certificate

## RENAMED Requirements

- FROM: `### Requirement: A dedicated health listener serves /health and /healthz`
- TO: `### Requirement: A dedicated health listener serves the probes over plain HTTP`
