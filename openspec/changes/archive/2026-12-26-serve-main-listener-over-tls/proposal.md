# Proposal: serve-main-listener-over-tls

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:443b5eee92b9

Track: `design` (adds Requirements to `operator-surface` and `security-config`). Closes #1173, and #1020: this change
corrects the outdated `security-config` requirement #1020 names. **Breaking**: a deployment that sets
`security.tls.server` has its HTTP API move from `http` to `https`. No gate file changes.

## Why

`security.tls.server` is applied by the metrics server and the websocket output only. A deployment that turns on TLS
and requires client certificates gets both on those two, while the main HTTP listener, which serves the whole API,
answers anyone in clear text. Nothing is refused or logged. The owner ruled on 2026-12-26 that the main listener
applies the block and the dedicated health listener stays plain HTTP.

## What changes

With the block enabled, every route of the main listener is served over TLS only, `/healthz`, `/readyz` and `/docs`
included. With client certificates required, all of them need one. Without the block, nothing changes.

Measured on a trial build (`notes/probe.md`), asking the main listener for `/readyz`:

| Block | `http://` | `https://`, no client certificate | `https://` with one its CA signed |
| --- | --- | --- | --- |
| absent (today, and after) | 200 | not served | not served |
| TLS on | 400 | 200 | 200 |
| client certificate required | 400 | handshake refused | 200 |
| client certificate required, and its name not in `allowed_client_cns` | 400 | handshake refused | handshake refused |

## Who notices

- **A deployment that set the block for metrics or the websocket.** Its API clients and probes must change to
  `https://` and trust a certificate that covers the host name they use. A plain request answers 400, so a liveness
  probe left on `http` fails, and Kubernetes then restarts a healthy process again and again. Where client certificates
  are required, API clients need one too, and its name on `allowed_client_cns` if that is set. The list is shared, so
  a name added for the API also admits that client to metrics and the websocket.
- **A deployment whose block cannot be applied**, with metrics off and no websocket: automatic certificates (`acme`),
  client certificates without TLS, or an unreadable client CA file. It starts today; `StartAll` will fail.
- **bbops and semboids** set no `security` block (the issue's reading), so nothing changes for them.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Health checks when client certificates are required: the plain health listener also answers the readiness check**
  (recommended). A Kubernetes HTTP probe cannot present a client certificate. A program must open that listener itself.
  With required client certificates and no health listener, use a command probe against the main HTTPS port. Verify the
  server name and CA, present a trusted client certificate and key with an allowed CN when configured, and require HTTP
  200 from `/healthz` for liveness and `/readyz` for readiness. Other options: only document this; or add a setting
  that opens the listener, which can come later.
- **No switch to keep the API in clear text** (recommended). A deployment that wants that must remove the block, which
  makes metrics and the websocket plain too. The other option adds a setting; it can come later.
- **A certificate that cannot be used stops the start before any port of the manager's own is opened** (recommended),
  with an error naming the main listener and the setting. The other option checks it while services are built; metrics
  and the websocket check at start.
- **The API document gives its address as "the address you loaded me from" when TLS is on** (recommended), so calls
  from the documentation page work. The other option, `https://localhost`, fails for a certificate that names a host.
- **Requiring client certificates without naming a CA to check them is refused at start** (recommended), on all three
  listeners. Today metrics and the websocket start and then refuse every client; the API would do the same while
  looking started. The other option leaves it, and refusing it after beta would be a break.
