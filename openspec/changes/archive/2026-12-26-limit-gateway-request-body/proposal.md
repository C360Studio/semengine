# Proposal: limit-gateway-request-body

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:dbd898dcc841

Track: `quick`. It changes two Requirements of `graph-gateway` and adds none. Closes #1174. Milestone
`v0.1.0-alpha.24`. No gate file changes.

## Why

graph-gateway reads a request body of any size into memory. One 512 MiB body sent to the smoke stack was answered 200
and left the process at 1.8 GB (#1174). The route needs no login, and its listener binds every network address by
default.

The owner decided on #1174 on 2026-12-26: refuse a body above a limit with 413, 1 MiB by default, with a configuration
key.

## What changes

- A new key of graph-gateway, `max_request_bytes`, is the largest request body in bytes. The default is 1048576 (1 MiB).
- A POST whose body is larger is answered HTTP 413 with one `errors` entry that names the key and the limit, and no
  `data`. Nothing is asked of the graph. A body of exactly the limit is served.
- The size is checked before the content, whether or not the client declared a length. A body that is both too large and
  not valid JSON answers 413.
- A negative value, one that is not a whole number, and one of the wrong type are refused when the component is
  created, as they are for `query_timeout_ms`.
- A 413 is not counted as an error in the component's health, as a 400 is not.

## Who breaks

A client that sends a body above 1 MiB gets 413 where it was answered before. Send a smaller request, or raise
`max_request_bytes`. No existing configuration is refused.

None is known. The clients of this route in semsource, semconnect, semteams, semmachina and bbops send fixed queries with
a few short variables. semboids has none. The commits read are in `notes/consumers.md`.

## Not included

- The time a query takes to check (#1180, found here). A 32 KiB query can hold a CPU for 5 s, and this limit does not
  prevent that. The likely fix refuses more queries, so it is the owner's decision before beta.
- A limit on how many requests run at once. The limit here is for each request.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`0` means the default of 1 MiB** (recommended), as `0` does for the timeout. The limit then cannot be switched off,
  only raised. The other option is that `0` means no limit.

## Impact

Code: `gateway/graph-gateway/config.go`, `component.go`. Tests: the same package. Docs: its `README.md`, `MIGRATION.md`
and `doc.go`, the row in `docs/repository-map.md`, and the `gateway/graph-gateway` row of `docs/admission-ledger.yaml`.
No exported function changes; `Config` gains one field.

Merge order: any. #1176 (#1173) changes the listener in `service`, not this package. #1177 and #1178 are in other
packages. All may touch the ledger, in other rows.
