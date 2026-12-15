# Tasks: fix-749-nats-url-credentials

One pull request. Premises are at base `1ac93950`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 The log lines at `natsclient/client.go:333`, `:492` and `:565` name servers without credentials (D1). Check:
  a test connects to an embedded server that requires a token carried in the URL, captures every log record at debug
  level, and finds all three lines naming the host and no record holding the token; table cases cover user and
  password, a token, no scheme, a list, a path and query, and the unreadable entries. Seen to fail first.
- [ ] 1.2 Connect's error for a URL that does not parse holds no part of the URL's credential (D2,
  `natsclient/client.go:514`). Check: a test over the first two rows of the design's table and a list with one bad
  entry; it finds neither the credential nor a piece of it in the error. Seen to fail first.
- [ ] 1.3 The `URLs` doc comment (`natsclient/client.go:338`) says that the value can hold a credential. Check:
  `task verify` on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-749-nats-url-credentials` in one documents-only commit, syncing the
  `transport-client` delta. Check: `task spec:check`.
