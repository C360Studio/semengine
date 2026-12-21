# Proposal: metrics-test-listener-614

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:7b2cce0406dd

Track: `quick`: a comment on one unexported field; no spec Requirement, capability, behaviour or exported surface
changes. Closes #614.

## Why

`Metrics` keeps an unexported `testListener net.Listener` (`service/metrics.go:43-46`) that only this package's tests
set (`service/metrics_owner_test.go:33`, `service/boot_config_test.go:150`, `service/startup_observability_test.go:401`)
and whose address tests read. `startServer` (`service/metrics.go:227-234`) serves on it in place of the configured
port. The rule "production code carries no back door" (`AGENTS.md` § 4) allows unexported test-only code carried by
the port under Bounded port scope, and the admission ledger's `service` row already lists the field as retained for
that reason. The code does not say why the field may stay, only why tests use it. #614 asks for one of two fixes and
leaves the choice to the fix.

Why tests need it, checked on `main` at `de04db2b`: port 0 means the default 9090 twice, in `service.NewMetrics`
(`service/metrics.go:77-78`) and in `metric.NewServer` (`metric/handler.go:42-44`), and `metric/doc.go:160-162`
documents `NewServer(0, "", ...)` as the default configuration. No configuration can ask for a port the kernel picks.

## What changes

The field's doc comment says, in plain words and without port history, why it may stay: only this package's tests
set it, always before `Start` or the manager's claim; production code never sets it, so a configured `Metrics` always
binds its configured port; being unexported and read only when the server starts, it cannot swap the listener under a
running server. It keeps the existing reason tests use it. The matching comment on `newListenerMetrics`
(`service/metrics_owner_test.go:23-26`) is brought in line. No code, test or spec changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Keep `testListener` and say why in the code.** Recommended: the comment above. Other option: let port 0 ask for a
  kernel-picked port and drop the field. That changes the documented meaning of `metric.NewServer(0, ...)`; a test
  server would bind every interface until #861 (beta.4) adds a bind host; the subtest of
  `TestMetricsBindFailureClosesSharedAndStartsNoLaterService` that pauses inside the metrics bind, to show the main
  listener is bound first, has no other seam and would be lost; and an explicit `"port": 0` in a deployed
  configuration would move from 9090 to a random port unless `MetricsConfig.Port` learned to tell an omitted port
  from 0, an exported-type change.
- **Port 0 keeps meaning 9090.** Recommended: no change to the `metric.NewServer` or `service.NewMetrics` defaults.

## Not in scope

semteams' rule rig picks two free ports and closes them before the runtime binds (semteams at `fb526d9f`,
`cmd/semteams/rule_rig_integration_test.go:306-322`, a `// shortcut:` that waits for a native ephemeral bind of both
`http_port` and the metrics port). Serving it needs port 0 to mean "kernel-picked" in configuration and an exported
way to read the bound addresses back, for the service manager as well as metrics: a consumer request of its own,
larger than #614, which this change does not file.

## Impact

`service/metrics.go` and `service/metrics_owner_test.go`, comments only; no gate file (this repository has no
`scripts/gate-files.sh`). The only other open claim, #1069 (#930), changes neither file.
