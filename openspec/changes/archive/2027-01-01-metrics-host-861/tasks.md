# Tasks: metrics-host-861

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:9a53d150974b`:
  <https://github.com/C360Studio/semengine/pull/1241#issuecomment-8281572125>

## 1. The change

- [x] 1.1 Tests first, in `service/metrics_host_test.go`: the metrics listener's own address is `127.0.0.1` with `host`
  `127.0.0.1`, `::1` with `::1`, and unspecified with it empty, both for a `Metrics` started by itself and for one a
  manager serves; a value that is not an IP address (`127.0.0.1:9090`, `[::1]`, `localhost`, a zone, a space, `null`, a
  number) is refused by `ConfigureFromServices`, naming `host`; a valid value reaches the service's configuration.
  Check: the loopback and refusal cases fail without the change, and `task mutate:check` detects the host dropped from
  the bind, every bind on `127.0.0.1`, and each refusal removed.
  Evidence: with only the `Host` field added, the four loopback cases failed, and so did the
  refusal cases other than the number, which the decoder already refuses. `task mutate:check` reports
  detection for seven wrong changes: those four, the refused listener left open, and the two `http_host` refusals
  removed from the shared helpers' other caller.
- [x] 1.2 `MetricsConfig.Host` and its checks, and the bind through `net.JoinHostPort` in `Metrics.startServer`
  (`service/metrics.go:225`), which both paths use, handed to `metric.Server.StartWithListener`
  (`metric/handler.go:67`); a listener the server refuses is closed. Check: the tests of 1.1 pass, and a failed start
  leaves the port free.
  Evidence: `go test -race ./service` passes for the metrics, main listener, TLS and startup tests. Choices:
  [notes/1.2.md](notes/1.2.md).
- [x] 1.3 `service/README.md`, `service/doc.go`, the comment of `StartHealthListener`, `metric/README.md`,
  `docs/boot.md` and the `service` row of `docs/admission-ledger.yaml` give the setting and its default, and still say
  that the health listener binds every address. Check: `task docs:check`; `task verify`.
  Evidence: `task verify` passed on a clean tree at `5a5db624`; the integration tests it selected include `service` and
  `internal/smoke`.

## 1b. First review round

The review at `a78e1cc2`: <https://github.com/C360Studio/semengine/pull/1241#issuecomment-8282501153>.

- [x] 1.4 A panic while the metrics server starts (`path` of `/health` or `/`) closes the listener and reaches the
  caller. Check: `TestMetricsReleasesItsListenerWhenStartPanics` fails on `a78e1cc2` and passes after.
  Evidence: on `a78e1cc2` all four cases, standalone and through the manager, failed with the listener still accepting;
  they pass now. `task mutate:check` detects the close skipped on a panic, and the close skipped on a returned error.
- [x] 1.5 `TestMetricsListenerBindsHost` scrapes only an explicitly bound loopback, binds the unrelated main listener on
  loopback, says why it binds every interface, and no longer reads port 9090 as a missing listener. Check: the dropped
  host and the every-bind-on-`127.0.0.1` changes are still detected.
  Evidence: both detected. The cases with no host now open no connection, so another program on the port cannot answer.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  APPROVE at `c916dbe1`, second round:
  <https://github.com/C360Studio/semengine/pull/1241#issuecomment-8283571876>
- [x] 2.2 Archive: `openspec archive metrics-host-861` in one documents-only commit. Check: `task spec:check`.
