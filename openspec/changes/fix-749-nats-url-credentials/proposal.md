# Proposal: fix-749-nats-url-credentials

Approved-by:

Track: `design` (adds one Requirement to `transport-client`). Closes #749. Milestone `v0.1.0-alpha.18`, first in its
order. No gate file changes.

## Why

A NATS server URL can carry a token or a password (`nats://<token>@host:4222`, `nats://user:pass@host:4222`).
`natsclient` writes its URLs to the log three times for each connected client, once at debug level and twice at info
level, so the credential is in the log of every product that passes one this way. There is a second way out that the
issue does not name: when a URL cannot be parsed, for example because the password holds an unescaped `/`, the error
`Connect` returns quotes the whole URL, and whoever logs that error logs the password.

## What changes

- The three log lines name each server by scheme, host and port only: `nats://host:4222`.
- When a server URL cannot be parsed, `Connect`'s error says so and names the servers the same way, without nats.go's
  text, which quotes the URL.
- An entry that cannot be read safely is shown as `[unreadable server URL]`, never as written.

`Client.URLs()` still returns the URLs as given, because callers dial with them; its doc comment says that the value
can hold a credential.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The log names servers by scheme, host and port** (recommended): user, password, token, path and query are left
  out. Anyone reading the log still sees which servers were dialled. The other option masks only the password, which
  would still print a token, because a token sits where the user name goes (D1).
- **The fix also covers the error for a URL that cannot be parsed** (recommended): the operator is told that a URL in
  the list is bad and sees the ones that can be read, but not the parser's reason, since that reason can quote part of
  the password. The other option fixes only the log lines and leaves this leak for another issue (D2).

## Impact

Code: `natsclient/client.go` and one new test file. Docs: the `URLs` doc comment and the `transport-client` spec. No
exported name or signature changes. A product that matched the old log text or the parser's error text sees new text.
