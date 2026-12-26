# Tasks: keep-nats-credential-out-of-bucket

One pull request, #1155. Premises are at base `17bd6116`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `config/manager.go`: the push leaves `urls` out, a stored `nats` keeps the URLs in use, and ignored URLs are
  warned about (D1 to D3). Check, seen to fail first: the `config` rows of the design's table.
- [x] 1.2 `service/message_logger_http.go` and `message_logger_kv_watch.go`: 403 for a configuration bucket, in the
  OpenAPI spec too, in the order of D5. Check, seen to fail first: the message logger rows of the design's table.
- [x] 1.3 Each new assertion shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.4 `config/README.md`, `config/doc.go`, `docs/boot.md` (step 1: a credential in a URL is not stored; how to clear
  an old copy), `service/README.md` and the `config` and `service` ledger rows. Check: `task docs:check`,
  `task ledger:diff`.
- [x] 1.5 The pull request body carries the release note, with the purge and the credential change. Check: the body.
- [x] 1.6 Check: `task verify` passes on a clean tree. Passed at `ce976f3d`, its `checks` and
  `integration` halves side by side.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive keep-nats-credential-out-of-bucket` in one documents-only commit, syncing the spec
  delta. Check: `task spec:check`.
