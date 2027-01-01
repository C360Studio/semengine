# Tasks: tls-loaders-284

One pull request, #1243 (`Closes #284`). Line numbers are at `1873a7ff`. No task changes a gate file.

## 1. Approval

- [ ] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 2. The package

- [ ] 2.1 Merge `main` with #1240 in it. Hold: #1240 merges first, because it imports `internal/tlsutil`
- [ ] 2.2 Write `pkg/tlsutil/product_test.go` in package `tlsutil_test`: a component factory takes `Dependencies.Security`
  and, as a product does, serves from `LoadServerTLSConfig` and calls that server with `LoadClientTLSConfig`. It covers
  each scenario of the two added requirements. Check: seen to fail before 2.3, since the package does not exist.
- [ ] 2.3 `git mv internal/tlsutil/*.go pkg/tlsutil/` and change the imports: `metric/handler.go:17`,
  `service/service_manager_http.go:21`, `output/websocket/websocket.go:20`, and #1240's `config/nats_options.go:14`.
  Check: `task build`, `go vet -tags integration ./...`, the moved tests unedited, 2.2 passes, and
  `git grep internal/tlsutil -- '*.go'` lists only comments for 3.1 and the pin-diff tests.
- [ ] 2.4 `task mutate:check` on `pkg/tlsutil/tlsutil.go`, each caught by the product test: client certificate made
  optional when required, and the configured CA files not added to the client's pool.

## 3. Documents

- [ ] 3.1 The loaders' doc comments and `doc.go` speak to a product, and say a nil server configuration means plain HTTP.
  `pkg/security/doc.go` names the package. Correct the path in the comments at `pkg/security/product_test.go:162`,
  `service/main_listener_tls_helpers_test.go:29` and `internal/harness/toolcheck/portstatus_test.go:104`.
- [ ] 3.2 The ledger's `pkg/tlsutil` row: destination, purpose, a contract line for each function, tests. The path in the
  other rows that name it, `docs/repository-map.md:62`, `output/websocket/README.md:151` and `:202`, and
  `docs/adr/115-http-surfaces.md:76` (path only). Check: `task ledger:check`, `task docs:check`.
- [ ] 3.3 The pull request body carries the release note: the new package and its two functions, nothing else changed.

## 4. Close

- [ ] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [ ] 4.2 Archive the change and sync the spec after the approving review record. Check: `task spec:check`.
