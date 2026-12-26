# Design: serve-main-listener-over-tls

Issue #1173. Base `321d46e7`; every `file:line` is at that commit. Probe output: `notes/probe.md`.

## Context

- **Main listener.** `startMainListener` binds with `net.Listen` and serves plain HTTP
  (`service/service_manager_http.go:60-107`). `startAll` runs it before the metrics server and before any service
  (`service/service_manager.go:359-364`).
- **Health listener.** Plain, `/health` and `/healthz` only, opened by the program's own call to
  `StartHealthListener` (`service/service_manager_http.go:128-172`). No configuration key opens it.
- **The two that apply the block.** Metrics (`metric/handler.go:105-172`) and the websocket output
  (`output/websocket/websocket.go:185-227`) call `tlsutil.LoadServerTLSConfig` (`internal/tlsutil/tls.go`) and wrap the
  bound listener with `tls.NewListener`.
- **Where the block comes from.** `NewMetrics` reads `deps.BootConfig`, else `deps.Manager`'s configuration
  (`service/metrics.go:93-104`). The component manager passes the same block to every component
  (`service/component_manager.go:254`, `:536`), so the spec requirement "Nothing in SemEngine fills
  Dependencies.Security yet" is out of date.
- **What configuration loading already refuses.** An enabled block with no `cert_file` or `key_file`, one of them
  missing from disk, or a bad `min_version` (`config/config.go:298-337`). It does not read their contents, nor
  `client_ca_files`, `mode`, `acme`, or `mtls` without `enabled`.
- **API document.** The server URL is `http://localhost:<port>`, or `/` when `http_host` is set
  (`service/service_manager_http.go:329-335`).
- **Consumers.** bbops at `c24bc2e3` passes `BootConfig`, never opens the health listener, and builds
  `http://` URLs to its own API (`internal/host/runtime.go:458`, `internal/host/config.go:658`), which it must change
  before it sets a block. Other consumers were not read for this question.
- **Open pull requests.** #1177 (rules), #1178 (streams) and the #1174 lane (graph-gateway) change other code. No order
  is needed; where a document overlaps, whichever merges second merges `main`.

## Goals / Non-Goals

Goals: the main listener applies the block as the other two do; a probe can read liveness and readiness whatever the
block says; a block that cannot be applied stops the start.
Non-goals: public TLS loaders (#284), bind hosts (#861), a websocket login (#822), logins on the API (#84), ACME,
reloading a certificate without a restart, a setting that opens the health listener.

## Decisions

- **D1. The main listener loads the block and wraps its listener.** `ConfigureFromServices` keeps the block, read as
  `NewMetrics` reads it, through one unexported helper both use. `startMainListener` calls `LoadServerTLSConfig` first,
  then binds, then wraps with `tls.NewListener`. Alternative: `http.Server.ServeTLS`, which also turns on HTTP/2;
  rejected because the streaming and stop behaviour here is tested on HTTP/1.1, and the other two listeners stay on it.
- **D2. No route is exempt.** One port speaks one protocol, so `/health`, `/healthz`, `/readyz`, `/services`, `/docs`,
  `/openapi.json`, `/graph/triples`, and every service, component and gateway route are TLS only, before and after the
  commit. A client refused in the handshake reaches no middleware. `/docs` loads `/openapi.json` relatively, so it
  works over `https`; under required client certificates the browser must hold one.
- **D3. The health listener stays plain and gains `/readyz`,** with the main listener's answer. It already answers
  before `StartAll`; there `/readyz` says 503 `NOT READY`. Alternatives: only document the gap; or a configuration key.
- **D4. No opt-out.** Alternative: a key on the `service-manager` entry. It adds a second spelling of one fact, and
  leaves an open API one setting away.
- **D5. Errors fail `StartAll`.** The load runs before the bind, so the manager's main and metrics listeners are never
  opened and no service starts. The error reads `main HTTP listener: load security.tls.server: <cause>`. The
  existing rollback closes a health listener already open.
- **D6. The API document's server URL is `/` when TLS is on.**
- **D7. `mtls` with no `client_ca_files` is refused** by `LoadServerTLSConfig`, unless client certificates are optional
  and no `allowed_client_cns` is set. All three listeners get the check. Every configuration it refuses serves nobody
  today.
- **D8. One Info line when the main listener is up:** its address, TLS on or off, client certificate required or not.

### Probes, by deployment

| Deployment | Liveness | Readiness |
| --- | --- | --- |
| no TLS | main or health listener, as today | main listener as today, or health listener |
| TLS | main listener with the probe's scheme set to HTTPS, or health listener | the same |
| client certificate required, program opens the health listener | health listener | health listener (D3) |
| client certificate required, program does not open it | a command that presents a certificate, or `client_cert_optional` | the same |

`client_cert_optional` also loosens metrics and the websocket, and does not help where `allowed_client_cns` is set.

### What the start does with a bad block

| Block | Today, metrics off and no websocket | After |
| --- | --- | --- |
| certificate or key file absent | configuration loading fails | the same |
| certificate not PEM, or key of another certificate | starts | `StartAll` fails |
| client CA file absent or not PEM | starts | `StartAll` fails |
| `mode` `acme`, or `acme.enabled` | starts | `StartAll` fails |
| `mtls.enabled` with `enabled` false | starts | `StartAll` fails |
| client certificate required, no `client_ca_files` | starts | `StartAll` fails (D7) |

### What an adopter must know

With no block, nothing. With one, the boot says so (D5, D8), and so does the 400's body, `Client sent an HTTP request to
an HTTPS server.` Only the documents (`docs/boot.md`, `service/README.md`) say that readiness under required client
certificates needs `StartHealthListener`.

## Tests

Each is seen to fail first. The oracle is a `crypto/tls` client, with certificates made in the test.

| Behaviour | Test drives |
| --- | --- |
| D1, D2 | the table in the proposal, for `/healthz`, `/readyz`, `/docs`, `/openapi.json`, a service route and a component route, before and after the commit |
| D1 source | the block taken from `BootConfig` when set, else from `Manager` |
| D1 streaming | the message logger's KV watch delivers an event over TLS, and `StopAll` ends it |
| D3 | the health listener stays plain with client certificates required; `/readyz` is 503 before the commit and 200 after |
| D5, D7 | each row of the bad-block table: the error names the main listener, its port is free, no service started |
| D6 | the server URL with TLS on and `http_host` empty |
| D7 | the loader's cases: required, optional, optional with a name list |
| D8 | the line's fields with TLS off, on, and with a certificate required |

## Risks / Trade-offs

- The certificate files are read at start only: a renewed certificate needs a restart, or the API expires with it.
- `net/http` logs one line for each failed handshake, so an `http` probe left unchanged fills the log.
- The health listener answers in clear text on every interface, as today: keep its port inside the deployment's network.

## Migration Plan

For the release note. Only for a deployment with `security.tls.server.enabled` or `security.tls.server.mtls.enabled`:

1. Change every client of the main port to `https://`, and give it the CA and, where required, a client certificate.
2. Change probes as in the table above. The health listener's readiness check exists only after the upgrade.
3. Check that the block can be applied. `StartAll` fails for the rows above; configuration loading does not report them.
4. To keep the API plain, remove the block; metrics and the websocket become plain too.

## Open Questions

None beyond the proposal's decisions.
