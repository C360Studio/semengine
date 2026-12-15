# Design: fix-749-nats-url-credentials

Issue #749. Base `1ac93950`. Every `file:line` below is at that commit.

## Context

- **Log lines.** `natsclient/client.go:333` (Debug, "Created NATS client"), `:492` (Info, "Connecting to NATS") and
  `:565` (Info, "Successfully connected to NATS") log the URL string as given. A search of non-test Go files found no
  other log call that takes a server URL. The issue's `NewSibling` is not in the tree.
- **Connect's error.** `:506` passes the string to `nats.Connect`, and `:514` wraps its error as transient. nats.go
  splits the string on commas first (`nats.go:1977-1989` at v1.56.0), then returns `url.Parse`'s error unchanged
  (`:2274-2277`). Measured with `nats.Connect` at v1.56.0, with the host lookup left to the dial as the client does:

  | URL | Error |
  | --- | --- |
  | `nats://user:pa/ss@127.0.0.1:1` | `parse "nats://user:pa/ss@127.0.0.1:1": invalid port ":pa" after host` |
  | `nats://tok,en@host:bad` | `parse "nats://en@host:bad": invalid port ":bad" after host` |
  | `nats://tok,en@127.0.0.1:1` | `dial tcp: lookup tok: no such host` |
  | `nats://secret.invalid/part@127.0.0.1:4222` | `dial tcp: lookup secret.invalid: no such host` |
  | `nats://user:99999/rest@127.0.0.1:1` | `dial tcp: address 99999: invalid port` |
  | `nats://tok@127.0.0.1:1` (nothing listens) | `nats: no servers available for connection` |
  | `nats://tok@no.such.invalid:1` | `dial tcp: lookup no.such.invalid: no such host` |

  So a credential can leave through a parse error and through a dial error, whose type is not `*url.Error`. This
  confirms the first ruling's counterexamples (PR #1006 comment 7740493241). The second ruling's
  `nats://MARKER.invalid,nats://tail@host:4222` (comment 7740684499) returns `dial tcp: lookup MARKER.invalid: no such
  host` when the dialer answers with that failure, and `nats://user:pa,MARKER,nats://tail@host:4222` returns
  `parse "nats://user:pa": invalid port ":pa" after host`.
- **After Connect returns**, no path prints a dial error: the client sets no reconnect-error handler
  (`natsclient/client.go:399-412`).
- **`Client.URLs()`** (`:339`) returns the string as given. Tests dial with it
  (`processor/rule/delivery_integration_test.go:1131`, `service/config_boot_process_restart_integration_test.go:72`).
- **Component health messages** already replace `nats://` URLs (`health/status.go:70`).

## Goals / Non-Goals

Goals: no credential from a server URL in a log line or an error `natsclient` writes. Non-goals: the class of
Connect's error for a bad URL (transient today, unchanged); URLs in `natsfixture`'s test failure text, whose password
is random and dies with its container; credentials a caller logs from `URLs()` itself.

## Decisions

**D1. One private formatter for all three logs (recommended).** It shows scheme, host and port for unambiguous
servers; the dial input and `URLs()` are unchanged. It splits on commas, trims, and drops empty entries as nats.go
does, and returns the text and whether every entry was readable. The rules, on the text as written:

1. An entry starts with `nats://`, `tls://`, `ws://` or `wss://`, or holds no `://` and is read as `nats://`. Any
   other scheme is unreadable, since it can be part of a token (`tok://en@host`).
2. An entry that does not parse, has no host, or holds an `@` after its first `/`, `?` or `#` is unreadable: in
   `nats://user:12/34@host` the parser takes `user:12` for the host.
3. If any entry after the first contains `@`, show one `[unreadable server URL]` for the whole list and mark it
   unreadable, regardless of scheme. A scheme after the comma proves nothing: `nats://a:4222,nats://tok@b:4222` is
   both a list of two servers and the user `a` with the raw password `4222,nats://tok`.

Why this is enough: user info ends at an `@`. When it holds a comma, that `@` is in a later entry and rule 3 applies.
When it holds none, it lies inside one entry: after the first, rule 3 applies again; in the first, rules 1 and 2 leave
only a host that follows the entry's last `@`. `nats://tok@a:4222,nats://b:4222` still shows both names.

Measured with a throwaway copy of the rules: every credential of up to five pieces, placed unescaped in ten URL
shapes (3,048,650 inputs), never put the marker in the text. The pieces are a marker letter, a digit, each of
`, / ? # @ : %`, `://`, a space, `[`, `]`, a backslash, `,nats://` and `,ws://`. The last two are new: with up to three
pieces, an exception to rule 3 for entries that start with a scheme leaks 530 times with them and never without them.

Other option: `url.URL.Redacted()`, which masks a password but prints a user name, and a NATS token is a user name.
Adopter seam: a caller does nothing and the log is safe. One who wants the names of a list back passes one user and
password with `WithCredentials` (`natsclient/options.go:70`), which nats.go uses for every URL without user info
(`nats.go:3226-3238`, read, not measured); `natsclient` has no such option for a token.

**D2. A fixed message when the formatter could not read every entry (recommended).** `Connect` then wraps, in place
of nats.go's error, `invalid or ambiguous server URLs: percent-encode the credentials, and try one server at a time to
see the cause`. One valid server URL whose credential is percent-encoded is always readable, so that advice works. The
one condition covers both leaks: a string nats.go cannot parse holds an entry the formatter cannot parse, and a host
that may be part of a credential is an unreadable entry. The message quotes nothing from the
URLs; the log line before the dial names the servers that are safe to name. The error stays transient, and every
failure of a readable list passes through unchanged. An ended context is still reported as such, since it is checked
first (`:508-512`). Costs: for an unreadable list the cause (a refused login, say) is not in the error, and
`errors.Is` on it no longer matches. Other options: test for `*url.Error` only (misses the dial errors above), or
leave the error for another issue.

**Tests: an enumeration, not a generator.** The inputs interact, and a short credential already reaches every rule, so
the test walks every credential of up to three of the pieces above in the ten shapes (7,530 inputs). It is complete
for its bound and needs no seed. Taking out rule 1, 2 or 3 leaks 9, 351 and 801 times. The oracle is the marker
letter's absence, which knows nothing of the rules.

## Risks / Trade-offs

- A working list with user info after its first entry, written in full or not, loses its names in the log and the
  cause in a failed Connect's error. Keeping them would mean printing part of a password in the other reading of the
  same text.
- An operator whose list is unreadable learns what to try, not which entry failed.

## Migration Plan

One pull request. Revert is the pull request's revert.

## Open Questions

1. Show scheme, host and port only where certain, the whole list unreadable when any entry after the first holds an
   `@` (D1)? Recommended: yes.
2. Return the fixed message whenever an entry is unreadable (D2)? Recommended: yes.
