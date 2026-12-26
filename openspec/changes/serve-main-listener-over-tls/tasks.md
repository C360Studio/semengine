# Tasks: serve-main-listener-over-tls

One pull request, #1176. Premises are at base `321d46e7`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `internal/tlsutil/tlsutil.go` (`applyMTLSConfig`): refuse client certificates with no CA to check them (D7).
  Check, seen to fail first: the D7 rows of the table below.
- [ ] 1.2 `service/service_manager.go`, `service/service_manager_http.go:60-107`, `service/metrics.go:93-104`: the main
  listener applies the block, reports it, and fails the start when it cannot (D1, D2, D5, D8). Check, seen to fail
  first: those rows.
- [ ] 1.3 `service/service_manager_http.go:121-170`: `/readyz` on the health listener, its doc comment and its logged
  route list (D3). `:329-335`: the server URL (D6). Check, seen to fail first: those rows.
- [ ] 1.3b The test #1020 asks for: a factory receives the configured block (`service/component_manager.go:536`).
  Check: the test, shown able to fail by a mutant that drops the field.
- [ ] 1.4 The new assertions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.5 `service/README.md`, `service/doc.go`, `docs/boot.md`, `docs/contract.md`, `config/README.md`,
  `pkg/security/doc.go`, the doc comment of `internal/tlsutil`, `output/websocket/README.md` and the ledger rows of
  `service`, `pkg/security` and `internal/tlsutil`: which listeners apply the block and which stay plain
  (health, profiling), `docs/boot.md:188` on where the TLS settings go, how probes reach each deployment,
  and that the component manager fills `Dependencies.Security`. Check: `task docs:check`, `task ledger:diff`.
- [ ] 1.6 The pull request body carries the release note (the design's Migration Plan), saying what fails: a plain
  request, or `StartAll`. Check: the body.
- [ ] 1.7 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive serve-main-listener-over-tls` in one documents-only commit, syncing the spec deltas
  and correcting the Purpose of `security-config`, which names only the metrics server. Check: `task spec:check`.

## Tests the tasks name

Each is seen to fail first. The oracle is a `crypto/tls` client, with certificates made in the test.

| Behaviour | Test drives |
| --- | --- |
| D1, D2 | the table in the proposal, a name on and off `allowed_client_cns` included, for `/healthz`, `/readyz`, `/docs`, `/openapi.json`, a service route and a component route, before and after the commit |
| D1 source | the block taken from `BootConfig` when set, else from `Manager` |
| D1 streaming | the message logger's KV watch delivers an event over TLS, and `StopAll` ends it |
| `Dependencies.Security` (#1020) | a component factory built by the component manager receives the configured block |
| D3 | the health listener stays plain with client certificates required; `/readyz` is 503 before the commit and 200 after |
| D5, D7 | each row of the bad-block table: the error names the main listener, its port is free, no service started |
| D6 | the server URL with TLS on and `http_host` empty |
| D7 | the loader's cases: required, optional, optional with a name list; and `StartAll` refusing the required case |
| D8 | the line's fields with TLS off, on, and with a certificate required |
