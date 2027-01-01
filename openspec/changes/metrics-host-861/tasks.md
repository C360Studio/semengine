# Tasks: metrics-host-861

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Tests first, in `service/metrics_host_test.go`: the metrics listener's own address is `127.0.0.1` with `host`
  `127.0.0.1`, `::1` with `::1`, and unspecified with it empty, both for a `Metrics` started by itself and for one a
  manager serves; a value that is not an IP address (`127.0.0.1:9090`, `[::1]`, `localhost`, a zone, a space, `null`, a
  number) is refused by `ConfigureFromServices`, naming `host`; a valid value reaches the service's configuration.
  Check: the loopback and refusal cases fail without the change, and `task mutate:check` detects the host dropped from
  the bind, every bind on `127.0.0.1`, and each refusal removed.
- [ ] 1.2 `MetricsConfig.Host` and its checks, and the bind through `net.JoinHostPort` in `Metrics.startServer`
  (`service/metrics.go:225`), which both paths use, handed to `metric.Server.StartWithListener`
  (`metric/handler.go:67`); a listener the server refuses is closed. Check: the tests of 1.1 pass, and a failed start
  leaves the port free.
- [ ] 1.3 `service/README.md`, `service/doc.go`, the comment of `StartHealthListener`, `metric/README.md`,
  `docs/boot.md` and the `service` row of `docs/admission-ledger.yaml` give the setting and its default, and still say
  that the health listener binds every address. Check: `task docs:check`; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive metrics-host-861` in one documents-only commit. Check: `task spec:check`.
