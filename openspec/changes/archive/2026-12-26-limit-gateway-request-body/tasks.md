# Tasks: limit-gateway-request-body

One pull request. Premises are at `main` `321d46e7`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `Config` (`gateway/graph-gateway/config.go:22`) gains `max_request_bytes`, with its default, its check in
  `Validate` and its schema entry. Check, seen to fail first: omitted and `0` give 1048576, a positive value is kept,
  and `-1`, `1.5` and `"1MiB"` are refused at construction and by `DeclarePorts`, naming the key.
- [x] 1.2 `serveGraphQL` (`gateway/graph-gateway/component.go:148`) reads the body through `http.MaxBytesReader` before
  it decodes. Check, seen to fail first: a body one byte over the limit is 413 with `errors` and no `data`, with and
  without a declared length, when it is not JSON, and when only trailing spaces are over; a body of exactly the limit
  is 200; the cases of `TestRequestBodyRefused` still answer 400; `ErrorCount` stays 0.
- [x] 1.3 The refusals shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.4 A body far over the limit sent to a real listener. Check: the status and the memory in use, in `notes/1.md`.
- [x] 1.5 `README.md`, `MIGRATION.md` and `doc.go` of the package, `docs/repository-map.md`, and the ledger row. Check:
  `task docs:check`.
- [x] 1.6 Check: `task verify` passes on a clean tree (at `5302d441`; only this file changed after it).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1179#issuecomment-8103693094>.
- [x] 2.2 Archive: `openspec archive limit-gateway-request-body` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
