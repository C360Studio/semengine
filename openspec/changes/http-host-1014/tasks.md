# Tasks: http-host-1014

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Tests first, in `service/service_manager_http_host_test.go`: the bound listener's own address is `127.0.0.1`
  with `http_host` `127.0.0.1`, `::1` with `::1`, and unspecified with it empty; a value that is not an IP address
  (`127.0.0.1:8080`, `[::1]`, `localhost`, a space) is refused by `ConfigureFromServices`, naming `http_host`, with no
  service constructed; a valid value reaches the manager's configuration; the generated API document's
  server URL is `http://localhost:<port>` with `http_host` empty and `/` with it set. Check: the loopback, refusal and
  `/` cases fail without the change.
- [ ] 1.2 `ManagerConfig.HTTPHost`, its check in `Validate`, the bind through `net.JoinHostPort`, and the API document's
  server URL. Check: the tests of 1.1 pass.
- [ ] 1.3 `service/README.md`, `service/doc.go`, `docs/boot.md` and the `service` row of `docs/admission-ledger.yaml`
  give the setting and its default, and say that the health listener binds every interface. Check: `task docs:check`;
  `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive http-host-1014` in one documents-only commit. Check: `task spec:check`.
