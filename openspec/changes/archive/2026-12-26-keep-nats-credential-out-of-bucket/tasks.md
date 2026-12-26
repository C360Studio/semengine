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
- [x] 1.3 The assertions listed in `notes/1.md` shown able to fail with `task mutate:check`; the new ones not shown are
  named there. Check: the verdicts in `notes/1.md`.
- [x] 1.4 `config/README.md`, `config/doc.go`, `docs/boot.md` (step 1: a credential in a URL is not stored; how to clear
  an old copy), `service/README.md` and the `config` and `service` ledger rows. Check: `task docs:check`,
  `task ledger:diff`.
- [x] 1.5 The pull request body carries the release note, with the purge and the credential change. Check: the body.
- [x] 1.6 Check: `task verify` passes on a clean tree. Passed at `5aa1ebc1`, its `checks` and
  `integration` halves side by side.

## 2. Review and archive

- [x] 2.0 Review round 1 (<https://github.com/C360Studio/semengine/pull/1155#issuecomment-8093663155>): the warning is
  logged after the configuration's lock is released, on both paths; task 1.3 narrowed; the search the scope does not
  allow excluded in `notes/1.md`. Check: the two "inside the lock" rows in `notes/1.md`.

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `10815f19`:
  <https://github.com/C360Studio/semengine/pull/1155#issuecomment-8094791097>
- [x] 2.2 Archive: `openspec archive keep-nats-credential-out-of-bucket` in one documents-only commit, syncing the spec
  delta. Check: `task spec:check`.
