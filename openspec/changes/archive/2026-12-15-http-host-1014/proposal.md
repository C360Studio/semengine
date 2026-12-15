# Proposal: http-host-1014

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:8ab33d345d42

Track: `quick`: changes two existing requirements of one capability (`operator-surface`) and adds none.
Closes #1014. Milestone `v0.1.0-alpha.17.1`.

## Why

The service manager's main HTTP listener always accepts connections on every network interface. `ManagerConfig` has
`http_port` and no host, and the bind is `net.Listen("tcp", ":"+port)` (`service/service_manager_http.go:75`). A
product that must keep the listener on the local machine has no setting for it. boxbotix/bbops#115 is blocked on this:
its accepted design needs the socket itself bound to `127.0.0.1`.

## What changes

- The `service-manager` configuration takes an optional `http_host`, the IP address the main listener binds, IPv4 or
  IPv6. Absent or empty, the listener binds every interface, as today.
- A value that is not an IP address, such as `127.0.0.1:8080`, is refused by `ConfigureFromServices` before any
  service is built, with an error that names `http_host`.
- With `http_host` set, the API document (`/openapi.json`) gives its server address as `/` instead of
  `http://localhost:<port>`, so "Try it out" on `/docs` calls the address the page came from.
- The documents that say the main listener always binds every interface state the setting and its default, and say that
  the health listener (`StartHealthListener`) and the metrics listener still bind every interface.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only an IP address is accepted, not a name such as `localhost`.** Recommended: a name can stand for several
  addresses and Go binds at most one of them, which its own documentation advises against, and a misspelled name would
  be found only when the process tries to bind. The cost: someone who writes `localhost` gets an error and must write
  `127.0.0.1` or `::1`. Names can be allowed later without breaking a configuration. Other option: accept names too,
  and refuse only values that cannot be one.
- **The key is `http_host`, beside `http_port`.** Recommended: it is the name the issue gives, and the existing keys
  for this listener start with `http_`. Other option: another name, before a consumer depends on it.
- **The API document's server address follows `http_host`.** When `http_host` is empty or absent, keep the existing
  `http://localhost:<port>` server URL. When set, use the relative server URL `/` so Swagger UI calls the origin that
  served the document. Test both cases in the generated document.

## Impact

`service/service_manager_config.go`, `service/service_manager_http.go`, their tests, `service/README.md`,
`service/doc.go`, `docs/boot.md`, the `operator-surface` spec and the `service` row of `docs/admission-ledger.yaml`
(which also says every interface, though the issue does not list it). No exported signature changes and no existing
configuration stops working. Not here: the metrics listener (#861, #614), a host for `StartHealthListener`, and a
loopback default.

No gate file changes. PR #1011 (#798) also edits `docs/admission-ledger.yaml`, in another row; whichever merges second
merges `main`.
