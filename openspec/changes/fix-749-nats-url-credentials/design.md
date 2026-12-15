# Design: fix-749-nats-url-credentials

Issue #749. Base `1ac93950`. Every `file:line` below is at that commit.

## Context

- **Log lines.** `natsclient/client.go:333` (Debug, "Created NATS client"), `:492` (Info, "Connecting to NATS") and
  `:565` (Info, "Successfully connected to NATS") log the URL string as given. A search of non-test Go files found no
  other log call that takes a server URL. The issue's `NewSibling` is not in the tree.
- **Connect's error.** `:506` passes the string to `nats.Connect`, and `:514` wraps its error. nats.go v1.56.0 returns
  `url.Parse`'s error unchanged (`nats.go:2274-2277`). Measured with `nats.Connect` at v1.56.0:

  | URL | Error |
  | --- | --- |
  | `nats://user:pa/ss@127.0.0.1:1` | `parse "nats://user:pa/ss@127.0.0.1:1": invalid port ":pa" after host` |
  | `nats://s3cret@127.0.0.1:bad` | `parse "nats://s3cret@127.0.0.1:bad": invalid port ":bad" after host` |
  | `nats://tok@127.0.0.1:1` (nothing listens) | `nats: no servers available for connection` |
  | `nats://tok@no.such.invalid:1` | `dial tcp: lookup no.such.invalid: no such host` |

  The first two are a `*url.Error`. The inner reason alone can hold a piece of the password (`":pa"`).
- **`Client.URLs()`** (`:339`) returns the string as given. Tests dial with it
  (`processor/rule/delivery_integration_test.go:1131`, `service/config_boot_process_restart_integration_test.go:72`).
- **Component health messages** already replace `nats://` URLs (`health/status.go:70`).

## Goals / Non-Goals

Goals: no credential from a server URL in a log line or an error `natsclient` writes. Non-goals: the class of
Connect's error for a bad URL (transient today, unchanged); URLs in `natsfixture`'s test failure text, whose password
is random and dies with its container; credentials a caller logs from `URLs()` itself.

## Decisions

**D1. What a server is named by: scheme, host and port (recommended).** One unexported function in `client.go` splits
the string on commas, as nats.go does, adds `nats://` to an entry without a scheme, parses it, and prints
`scheme://host`. An entry that does not parse, has no host, or still holds an `@` after its host prints as
`[unreadable server URL]`: in `nats://user:12/34@host` the parser takes `user:12` for the host, so printing the host
would print part of the password. Other option: `url.URL.Redacted()`, which masks a password but prints a user name,
and a NATS token is a user name. Adopter seam: none; a caller does nothing and the log is safe.

**D2. Connect's error for a URL that does not parse: replaced (recommended).** When `nats.Connect`'s error is a
`*url.Error`, Connect wraps a new error, `invalid server URL in <servers named as in D1>`, in its place. Other errors
pass through unchanged, since none of them quoted the URL. Costs: the parser's reason is lost, and `errors.As` to
`*url.Error` no longer matches; no code in the tree does that. Other options: keep the inner reason (can print a piece
of the password), or leave the error for another issue (the log lines would be fixed while a mistyped password still
reaches the log).

## Risks / Trade-offs

- An operator with a bad URL is told that an entry is bad, not why. A list names its readable entries, so the bad one
  is the one shown as unreadable.
- A password holding an unescaped comma splits into two entries, for nats.go as well. The rule holds for each piece on
  its own except a piece with no `@` that reads as a host: `nats://tok,en@host` gives `nats://tok`. nats.go dials `tok`
  as a server too, so such a URL does not connect as meant. Declared, not handled.

## Migration Plan

One pull request. Revert is the pull request's revert.

## Open Questions

1. Name servers by scheme, host and port (D1)? Recommended: yes.
2. Replace the parse error in the same change (D2)? Recommended: yes.
