# Delta: operator-surface

## MODIFIED Requirements

### Requirement: The service manager serves only diagnostics until boot commits

`StartAll` SHALL bind its main listener to `http_port` (default 8080) on the IP address in `http_host`, or on every
interface when that is absent or empty; `ConfigureFromServices` SHALL refuse any other `http_host`. Until boot commits,
the listener SHALL serve `/health`, `/healthz`, `/readyz`, `/services` and `/services/health`, and the component
manager's read-only routes when it provides them, and SHALL answer any other path with status 503 and the body
`NOT READY`.

#### Scenario: Before and after the commit

- **WHEN** a manager has sealed its composition and serves its startup routes, and then every service has started
  and the full route set is committed
- **THEN** before the commit `/readyz` and `/graph/triples` each answer 503 with `NOT READY`; after it a committed
  route answers, and `/readyz` answers 200 with `READY`
- **AND** the test that verifies this is `TestStartupReadinessAndAtomicPromotion`

#### Scenario: The main listener's address

- **WHEN** managers start with `http_host` set to `127.0.0.1`, set to `::1`, and empty
- **THEN** the first listener's own address is `127.0.0.1`, the second's is `::1`, and the third's is the unspecified
  address, which is every interface
- **AND** the test that verifies this is `TestMainListenerBindsHTTPHost`

#### Scenario: A host that is not an IP address

- **WHEN** `ConfigureFromServices` is given an `http_host` of `127.0.0.1:8080`, `[::1]` or `localhost`
- **THEN** it returns an error naming `http_host`, and no service constructor has run
- **AND** the test that verifies this is `TestConfigureRefusesHTTPHostThatIsNotAnIPAddress`

### Requirement: /openapi.json documents the mounted routes

`/openapi.json` SHALL answer an OpenAPI 3.0.0 document whose `info` is `server_info` (defaults `SemEngine API`,
`SemEngine framework API`, `0.0.0`), whose one server URL is `http://localhost:<http_port>`, or `/` when `http_host` is
set, whose paths are each `HTTPHandler` service's paths under its prefix, and whose component schemas are those of every
registered spec's request and response types.

#### Scenario: A mounted service's routes

- **WHEN** a manager composes a service named `widgets` whose spec has the path `/items`, and `/openapi.json` is
  requested after boot
- **THEN** the body parses as JSON, its `openapi` is `3.0.0`, and its paths include `/widgets/items`
- **AND** the test that verifies this is `TestOpenAPIDocumentListsMountedRoutes`

#### Scenario: The server URL

- **WHEN** the document is generated with `http_host` empty, and with it set to `127.0.0.1`
- **THEN** its server URL is `http://localhost:<http_port>` in the first and `/` in the second
- **AND** the test that verifies this is `TestOpenAPIServerURLFollowsHTTPHost`
