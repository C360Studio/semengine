# Design: serve-main-listener-over-tls

Issue #1173. Base `924bb859`; every `file:line` is at that commit. Probe output: `notes/probe.md`, run at `321d46e7`,
since which no cited code has changed.

## Context

- **Main listener.** `startMainListener` binds with `net.Listen` and serves plain HTTP
  (`service/service_manager_http.go:60-107`). `startAll` runs it before the metrics server and before any service
  (`service/service_manager.go:359-364`).
- **Health listener.** Plain, `/health` and `/healthz` only, opened by the program's own call to
  `StartHealthListener` (`service/service_manager_http.go:128-172`). No configuration key opens it.
- **The two that apply the block.** Metrics (`metric/handler.go:105-172`) and the websocket output
  (`output/websocket/websocket.go:185-227`) call `tlsutil.LoadServerTLSConfig` (`internal/tlsutil/tlsutil.go`) and wrap
  the bound listener with `tls.NewListener`.
- **Where the block comes from.** `NewMetrics` reads `deps.BootConfig`, else `deps.Manager`'s configuration
  (`service/metrics.go:93-104`). The component manager passes the same block to every component
  (`service/component_manager.go:254`, `:536`), so the spec requirement "Nothing in SemEngine fills
  Dependencies.Security yet" is out of date. #1020 names it; this change closes it.
- **What `Config.Validate` already refuses.** An enabled block with no `cert_file` or `key_file`, one of them missing
  from disk, or a bad `min_version` (`config/config.go:298-337`). Loading does not call it; `config.Manager.Start` does
  (`config/manager.go:1590`). It does not read the files' contents, nor `client_ca_files`, `mode`, `acme`, or `mtls`
  without `enabled`.
- **API document.** The server URL is `http://localhost:<port>`, or `/` when `http_host` is set
  (`service/service_manager_http.go:329-335`).
- **Consumers.** bbops at `c24bc2e3` never opens the health listener, and builds `http://` URLs to its own API
  (`internal/host/runtime.go:458`, `internal/host/config.go:658`), to change before it sets a block. No other was read.
- **A fourth listener.** The profiling server, which a program starts to debug (`service/pprof.go:41`), stays plain.
- **Open pull requests.** #1178, #1181 and #1182 (streams), #1179 and #1185 (graph-gateway) change other code. No order
  is needed; where a document or ledger file overlaps, whichever merges second merges `main`.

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
  commit (ADR-115 makes this listener the front door). A client refused in the handshake reaches no middleware. `/docs`
  loads `/openapi.json` relatively, so it works over `https`; under required client certificates the browser must
  hold one.
- **D3. The health listener stays plain and gains `/readyz`,** through the main listener's handler, so there is still
  one readiness answer (ADR-109, Decision 2). Before `StartAll` it says 503 `NOT READY`. A product's middleware does not
  run there (ADR-030); it says only ready or not. Alternatives: only document the gap; or a configuration key.
- **D4. No opt-out.** Alternative: a key on the `service-manager` entry. It adds a second spelling of one fact, and
  leaves an open API one setting away.
- **D5. Load errors fail `StartAll`.** What `Config.Validate` refuses still fails there, earlier. The load runs before
  the bind, so the manager's main and metrics listeners are never opened and no service starts. The error reads
  `main HTTP listener: load security.tls.server: <cause>`. The existing rollback closes a health listener already open.
- **D6. The API document's server URL is `/` when TLS is on.**
- **D7. `mtls` with no `client_ca_files` is refused** by `LoadServerTLSConfig`, unless client certificates are optional
  and no `allowed_client_cns` is set. The loader's error is of the invalid class and names `client_ca_files`. The main
  listener, metrics and the websocket each fail to start with an error naming that key; its outer class is each
  server's own (metrics wraps it as fatal, `metric/handler.go:151-154`). Every block refused serves nobody today.
- **D8. No new log line.** Keep the existing startup summary (`service/service_manager.go:388`) and report TLS load
  failures through D5.

### Probes, by deployment

| Deployment | Liveness | Readiness |
| --- | --- | --- |
| no TLS | main or health listener, as today | main listener as today, or health listener |
| TLS | main listener with the probe's scheme set to HTTPS, or health listener | the same |
| client certificate required, program opens the health listener | health listener | health listener (D3) |
| client certificate required, no health listener | command probe of `/healthz` on the main listener | command probe of `/readyz` on the main listener |

With required client certificates and no health listener, use a command probe against the main HTTPS port. Verify the
server name and CA, present a trusted client certificate and key with an allowed CN when configured, and require HTTP
200 from `/healthz` for liveness and `/readyz` for readiness.

### What the start does with a bad block

| Block | Today, metrics off and no websocket | After |
| --- | --- | --- |
| certificate or key file absent, or a bad `min_version` | `config.Manager.Start` fails validation | the same |
| certificate or key file removed after validation or not PEM, or key of another certificate | starts | `StartAll` fails |
| client CA file absent or not PEM | starts | `StartAll` fails |
| `mode` `acme` or `acme.enabled`, with `enabled` true | starts | `StartAll` fails |
| `mtls.enabled` with `enabled` false | starts | `StartAll` fails |
| client certificate required, no `client_ca_files` | starts | `StartAll` fails (D7) |

With `enabled` false, ACME settings are ignored and the listener is plain, as on the other two.

### What an adopter must know

With no block, nothing. A block that cannot be applied fails the start (D5); with one that can, a plain request's 400
says `Client sent an HTTP request to an HTTPS server.` Only the documents (`docs/boot.md`, `service/README.md`) say how
to probe under required client certificates.

## Risks / Trade-offs

- The certificate files are read at start only: a renewed certificate needs a restart, or the API expires with it.
- `net/http` logs one line for each failed handshake, so an unchanged `http` probe also fills the log.
- The health listener answers in clear text on every interface, as today: keep its port inside the deployment's network.

## Migration Plan

For the release note. Only for a deployment with `security.tls.server.enabled` or `security.tls.server.mtls.enabled`:

1. Check that the server certificate covers the host names API clients use, not only those of metrics or the websocket.
2. Give every client of the main port `https://` and the CA. Where client certificates are required, give it one that
   `client_ca_files` signed, and add its name to `allowed_client_cns` if that is set; metrics and the websocket then
   admit it too.
3. Change probes in the same rollout as the program: the old one does not answer `https`, and the new one answers
   `http` with 400, on which Kubernetes restarts it when the probe is a liveness probe. Or, if the program opens the
   health listener, first move liveness there: both versions serve it. Its readiness check needs the new version.
   With required client certificates and no health listener, use the command probe under "Probes" above.
4. Check that the block can be applied. Validation does not report the rows above that fail `StartAll`.
5. To keep the API plain, remove the block; metrics and the websocket become plain too.
6. To go back, return clients and probes to `http`, and readiness to the main listener, with the old program.
