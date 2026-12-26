# Tasks: serve-main-listener-over-tls

One pull request, #1176. Premises are at base `321d46e7`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `internal/tlsutil/tls.go` (`applyMTLSConfig`): refuse client certificates with no CA to check them (D7).
  Check, seen to fail first: the D7 rows of the design's test table.
- [ ] 1.2 `service/service_manager.go`, `service/service_manager_http.go:60-107`, `service/metrics.go:93-104`: the main
  listener applies the block, reports it, and fails the start when it cannot (D1, D2, D5, D8). Check, seen to fail
  first: those rows of the test table.
- [ ] 1.3 `service/service_manager_http.go:155-157`: `/readyz` on the health listener (D3). `:329-335`: the server URL
  (D6). Check, seen to fail first: those rows.
- [ ] 1.4 The new assertions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.5 `service/README.md`, `service/doc.go`, `docs/boot.md`, `docs/contract.md`, `config/README.md`,
  `pkg/security/doc.go`, the doc comment of `internal/tlsutil`, `output/websocket/README.md` and the ledger rows of
  `service`, `pkg/security` and `internal/tlsutil`: which listeners apply the block, how probes reach each deployment,
  and that the component manager fills `Dependencies.Security`. Check: `task docs:check`, `task ledger:diff`.
- [ ] 1.6 The pull request body carries the release note (the design's Migration Plan), saying what fails: a plain
  request, or `StartAll`. Check: the body.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive serve-main-listener-over-tls` in one documents-only commit, syncing the spec deltas
  and correcting the Purpose of `security-config`, which names only the metrics server. Check: `task spec:check`.
