# Proposal: serve-main-listener-over-tls

Approved-by:

Track: `design` (adds Requirements to `operator-surface` and `security-config`). Closes #1173. **Breaking**: a
deployment that sets `security.tls.server` has its HTTP API move from `http` to `https`. No gate file changes.

## Why

`security.tls.server` is applied by the metrics server and the websocket output only. A deployment that turns on TLS
and requires client certificates gets both on those two, while the main HTTP listener, which serves the whole API,
answers anyone in clear text. Nothing is refused or logged. The owner ruled on 2026-12-26 that the main listener
applies the block and the dedicated health listener stays plain HTTP.

## What changes

With the block enabled, every route of the main listener is served over TLS only, `/healthz`, `/readyz` and `/docs`
included. With client certificates required, all of them need one. Without the block, nothing changes.

Measured on a trial build (`notes/probe.md`), asking the main listener for `/readyz`:

| Block | `http://` | `https://`, no client certificate | `https://` with one |
| --- | --- | --- | --- |
| absent (today, and after) | 200 | not served | not served |
| TLS on | 400 | 200 | 200 |
| client certificate required | 400 | handshake refused | 200 |
| client certificate optional, no name list | 400 | 200 | 200 |

## Who notices

- **A deployment that set the block for metrics or the websocket.** Its API clients, probes and bookmarks must change
  to `https://`, trust the certificate, and present a client certificate where one is required. A plain request
  answers 400. There is no switch that keeps the API plain; the alternative is to remove the block, which also makes
  metrics and the websocket plain.
- **A deployment whose block cannot be applied**, with metrics off and no websocket: automatic certificates (`acme`),
  client certificates without TLS, or an unreadable client CA file. It starts today; `StartAll` will fail.
- **bbops and semboids** set no `security` block (the issue's reading), so nothing changes for them.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Health checks when client certificates are required: the plain health listener also answers the readiness check**
  (recommended). Today it answers only the health and liveness checks, so readiness could be read only with a client
  certificate, which a Kubernetes HTTP probe cannot present. It says ready or not ready and nothing more. A program
  must open that listener itself; one that does not has to make client certificates optional, or probe with a command
  that presents one. Other options: change nothing and document that; or add a setting that opens the listener, which
  can come later without breaking anyone.
- **No switch to keep the API in clear text** (recommended). The other option adds a setting for deployments that want
  TLS on metrics only. It would keep the difference this issue is about, though visibly. It can be added later.
- **A certificate that cannot be used stops the start before any port of the manager's own is opened** (recommended),
  with an error naming the main listener and the setting. The other option checks it earlier, while services are
  built; the metrics server and the websocket check at start, so this one does too.
- **The API document gives its address as "the address you loaded me from" when TLS is on** (recommended), so calls
  from the documentation page work. The other option, `https://localhost`, fails for a certificate that names a host.
- **Requiring client certificates without naming any CA to check them against is refused at start** (recommended), on
  all three listeners. Today metrics and the websocket start and then refuse every client; the whole API would do the
  same while looking started. The other option leaves it: safe, but it could not be refused after beta without a break.
