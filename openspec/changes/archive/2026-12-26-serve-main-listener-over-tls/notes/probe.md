# Probe of the proposed listener

Run on 2026-12-26 at `321d46e7`, go1.26.12, darwin/arm64, with a throwaway `go test -overlay` of
`service/service_manager_http.go`; nothing of it is in the tree. The overlay loads the block with
`tlsutil.LoadServerTLSConfig` before the bind, wraps the listener with `tls.NewListener`, and adds `/readyz` to the health
listener. The certificate is self-signed for `127.0.0.1` and serves as server certificate, client certificate and
client CA. The client asks for HTTP/2 where offered (`ForceAttemptHTTP2`).

## Main listener, after boot

`/healthz`, `/readyz`, `/docs`, `/openapi.json` and `/services` gave the same three outcomes in each row. An `http`
request always got `HTTP/1.0 400`, body `Client sent an HTTP request to an HTTPS server.`

| Block | `https`, no certificate | `https`, certificate |
| --- | --- | --- |
| TLS | HTTP/1.1 200 | HTTP/1.1 200 |
| mTLS required | `remote error: tls: certificate required` | HTTP/1.1 200 |
| mTLS optional | HTTP/1.1 200 | HTTP/1.1 200 |
| mTLS optional, `allowed_client_cns: ["x"]` | `remote error: tls: bad certificate` | the same: its name is not `x` |
| mTLS required, no `client_ca_files` | `remote error: tls: certificate required` | `remote error: tls: unknown certificate authority` |

The last row started without an error and its health listener answered `/readyz` 200, while no client could use the API.

Every refused handshake wrote one line, such as
`http: TLS handshake error from 127.0.0.1:61873: client sent an HTTP request to an HTTPS server`.

## Health listener, plain `http`, in every row above

Before `StartAll`: `/healthz` 200 `OK`, `/readyz` 503 `NOT READY`. After: 200 `OK`, 200 `READY`.

## A block that cannot be applied

`StartAll`, called on a block no validation had read, returned these and bound no main listener. In a deployment,
`config.Manager.Start` refuses the first and last rows earlier. Each begins
`start HTTP diagnostics: main HTTP listener: load security.tls.server:`.

| Block | Rest of the error |
| --- | --- |
| certificate file absent | `tlsutil.LoadServerTLSConfig: load certificate failed: open /nope/cert.pem: no such file or directory` |
| certificate not PEM | `... load certificate failed: tls: failed to find any PEM data in certificate input` |
| key of another certificate | `... load certificate failed: tls: private key does not match public key` |
| client CA file absent | `tlsutil.applyMTLSConfig: read client CA file /nope/ca.pem failed: open /nope/ca.pem: no such file or directory` |
| client CA not PEM | `tlsutil.applyMTLSConfig: parse client CA certificate from <path>/junk.pem failed: invalid PEM data` |
| `mode: "acme"` | `... mode "acme" is not supported (must be "" or "manual") failed: invalid configuration` |
| `mtls` on, TLS off | `... mTLS is enabled but server TLS is not failed: invalid configuration` |
| `min_version: "1.4"` | `... parse min_version failed: invalid TLS version "1.4" (must be "1.2" or "1.3")` |

Not probed: a streaming response over TLS, and a TCP connect with no request. The design's tests cover the first.
