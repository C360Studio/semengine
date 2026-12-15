# Tasks: fix-749-nats-url-credentials

One pull request. Premises are at base `1ac93950`.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high) at `sha256:b7d30ab41e1e`:
  <https://github.com/C360Studio/semengine/pull/1006#issuecomment-7740858055>

## 1. The fix

- [x] 1.1 The log lines at `natsclient/client.go:333`, `:492` and `:565` use one private formatter (D1). Checks, each
  seen to fail first: (a) a client connects to an embedded server that requires a token carried in the URL; every log
  record is captured at debug level, all three lines name the host, and no record holds the token; (b) a table covers
  user and password, a token, no scheme, a list with user info on its first entry only (both names shown), the same
  list with it on the second (`nats://a:4222,nats://tok@b:4222`, unreadable), a list with one bad entry, a comma in a
  token and in a password before digits, an apparent host before `/`, `?` and `#`, an unknown scheme, and by name
  `nats://user:pa,MARKER,nats://tail@host:4222` and `nats://MARKER.invalid,nats://tail@host:4222`; (c) the enumeration
  in design "Tests", whose pieces include `,nats://` and `,ws://`, finds the marker in no text, and finds it when
  rule 1, 2 or 3 is taken out and when rule 3 excepts entries that start with a scheme.
- [x] 1.2 Connect returns the fixed message when an entry is unreadable (D2, `natsclient/client.go:514`). Check, seen
  to fail first: for the first five rows of the design's table and a list with one bad entry, neither the returned
  error nor any captured log record holds a piece of the credential, and the error is transient; for the last two
  rows the error still carries nats.go's text, and `errors.Is` matches `nats.ErrNoServers` on the sixth. The lookups
  go through the client's stand-in dialer (`netDial`), so no test needs DNS. Two checks by name, on the returned error
  and every captured log record: `nats://user:pa,MARKER,nats://tail@host:4222`, which fails to parse, and
  `nats://MARKER.invalid,nats://tail@host:4222`, with the stand-in answering every dial with a lookup failure that
  names `MARKER.invalid`. Neither holds `MARKER`, `pa` as a port, or `tail`. A Connect
  whose context ends during the dial still returns the context's error on an unreadable list.
- [x] 1.3 The `URLs` doc comment (`natsclient/client.go:338`) says that the value can hold a credential. Check:
  `task verify` on a clean tree.

- Evidence: `notes/1.md`; `task verify` on a clean tree at the PR head, recorded on the PR.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. APPROVE at `8018c50a` by gemini
  (gemini-4-carbon, high): <https://github.com/C360Studio/semengine/pull/1006#issuecomment-7745213647>
- [x] 2.2 Archive: `openspec archive fix-749-nats-url-credentials` in one documents-only commit, syncing the
  `transport-client` delta. Check: `task spec:check`.
