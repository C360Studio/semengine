# Tasks: fix-749-nats-url-credentials

One pull request. Premises are at base `1ac93950`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 The log lines at `natsclient/client.go:333`, `:492` and `:565` use one private formatter (D1). Checks, each
  seen to fail first: (a) a client connects to an embedded server that requires a token carried in the URL; every log
  record is captured at debug level, all three lines name the host, and no record holds the token; (b) a table covers
  user and password, a token, no scheme, an ordinary list, a list with one bad entry, a comma in a token and in a
  password before digits, an apparent host before `/`, `?` and `#`, and an unknown scheme; (c) the enumeration in
  design "Tests" finds the marker in no text, and finds it when rule 2 or rule 3 is taken out.
- [ ] 1.2 Connect returns the fixed message when an entry is unreadable (D2, `natsclient/client.go:514`). Check, seen
  to fail first: for the first five rows of the design's table and a list with one bad entry, neither the returned
  error nor any captured log record holds a piece of the credential, and the error is transient; for the last two
  rows the error still carries nats.go's text, and `errors.Is` matches `nats.ErrNoServers` on the sixth. The lookups
  go through the client's stand-in dialer (`netDial`), so no test needs DNS.
- [ ] 1.3 The `URLs` doc comment (`natsclient/client.go:338`) says that the value can hold a credential. Check:
  `task verify` on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-749-nats-url-credentials` in one documents-only commit, syncing the
  `transport-client` delta. Check: `task spec:check`.
