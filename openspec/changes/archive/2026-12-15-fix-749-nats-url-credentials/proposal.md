# Proposal: fix-749-nats-url-credentials

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:b7d30ab41e1e

Track: `design` (adds three Requirements to `transport-client`). Closes #749. Milestone `v0.1.0-alpha.18`, first in its
order. No gate file changes.

## Why

A NATS server URL can carry a token or a password (`nats://<token>@host:4222`, `nats://user:pass@host:4222`).
`natsclient` writes its URLs to the log three times for each connected client, once at debug level and twice at info
level, so the credential is in the log of every product that passes one this way. There is a second way out that the
issue does not name: when a URL cannot be parsed, for example because the password holds an unescaped `/`, the error
`Connect` returns quotes the whole URL, and whoever logs that error logs the password.

## What changes

- The three log lines show each server's scheme, host and port only: `nats://host:4222`. An entry that cannot be told
  apart from a credential is shown as `[unreadable server URL]`.
- When a server URL cannot be parsed, or cannot be told apart from a credential, a failed `Connect` returns one fixed
  message that says what to do and quotes nothing from the URLs. Every other failure reads as it does today.

`Connect` dials exactly what it was given, as before. `Client.URLs()` still returns the URLs as given, because callers
dial with them; its doc comment says that the value can hold a credential.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The log shows scheme, host and port, and only where they are certain** (recommended): a password or token with an
  unescaped comma or slash can make part of itself look like a server. Where that could have happened the log says
  `[unreadable server URL]`. The cost: a list with credentials on any server after the first loses all its names in
  the log, and the reason when `Connect` fails, even when it is written in full and works, such as
  `nats://a:4222,nats://token@b:4222`. Credentials on the first server only, or given through `WithCredentials`, keep
  the names. The other option masks only the password, which would still print a token, because a token sits where the
  user name goes (D1).
- **The same change covers `Connect`'s error** (recommended): for a URL the log calls unreadable, the operator gets
  the fixed message in place of the reason the connection failed, since that reason can quote a piece of the
  credential. Retry behaviour does not change. The other option fixes only the log lines and leaves this leak for
  another issue (D2).

## Impact

Code: `natsclient/client.go` and one new test file. Docs: the `URLs` doc comment and the `transport-client` spec. No
exported name or signature changes. A product that matched the old log text or the parser's error text sees new text.
