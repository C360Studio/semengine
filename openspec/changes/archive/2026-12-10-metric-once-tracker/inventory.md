# Inventory: metric-once-tracker

What #68 asks: every SemStreams file that registers metrics behind a process-wide `sync.Once` is ported without
it, registering through `metric.RegisterOrGet` and keeping the collector it returns, or its port says why the
`sync.Once` stays. Checked against SemStreams `8b99efe9` and SemEngine `origin/main` at `4b4b499d` on 2026-12-10.

## How the list was made

- Pin: every non-test Go file under `8b99efe9` with `sync.Once` that also names a Prometheus collector or a
  registration call (`git grep -lE 'sync\.Once'`, then `grep -qE 'Register|prometheus\.'` on each). That gives 25
  files. The 17 below guard a metric registration; the rest guard a warning log, a close, a stop, a decoder or a
  cleanup, and are not #68's.
- Pin, wider: `sync.OnceFunc` and `sync.OnceValue` have no hit.
- Tree: `git grep -nE 'sync\.(Once|OnceFunc|OnceValue)' origin/main -- '*.go' ':!*_test.go'` has 17 hits; none
  guards a metric registration (each is a close, a stop, a first-event latch, a warning or harness code).
- Tree: every production `metric.RegisterOrGet` call assigns the collector it returns to the field or variable the
  code then writes to. The one direct registration, `service/startup_metrics.go:67`, is deliberate: it refuses a
  second collector of that name instead of adopting it, as its doc comment says, and uses no `sync.Once`.

## Pin sites and their disposition

| Pin site (`8b99efe9`) | Tree (`4b4b499d`) | Disposition |
| --- | --- | --- |
| `processor/graph-index/metrics.go:36` `metricsOnce` | `processor/graph-index/metrics.go:64-85` | Ported without it |
| `processor/graph-query/metrics.go:51` `metricsOnce` | `processor/graph-query/metrics.go:42-45` | Ported without it |
| `processor/graph-ingest/component.go:46-77`, twelve `*Once` | `processor/graph-ingest/metrics.go:301-349` | Ported without them |
| `processor/graph-ingest/poison_inventory.go:55` `poisonedEntitiesOnce` | `processor/graph-ingest/metrics.go:352` | Ported without it |
| `processor/graph-ingest/readiness.go:395` `readinessGaugesOnce` | `processor/graph-ingest/metrics.go:294`, `graph/readiness/gauges.go:126-153` | Ported without it |
| `processor/graph-embedding/metrics.go:72` `metricsOnce` | `processor/graph-embedding/metrics.go:43-46` | Ported without it |
| `processor/graph-clustering/metrics.go:96` `metricsOnce` | `processor/graph-clustering/metrics.go:36` | Ported without it |
| `processor/graph-index-temporal/metrics.go:43` `metricsOnce` | `processor/graph-index-temporal/metrics.go:58-64` | Ported without it |
| `pkg/fusion/engine_lens.go:72` `bodyFailuresOnce` (per engine, falls back to Prometheus' global registry) | `pkg/fusion/metrics.go:54-57` | Ported without it or the fallback |
| `processor/rule/metrics.go:74` `ruleMetricsOnce` | `processor/rule/metrics.go:168-207` | Ported without it |
| `processor/rule/cron_metrics.go:90` `cronNilOnce` (no registry: global) | `processor/rule/metrics.go:192-201` | Ported without it; no registry registers nothing |
| `processor/rule/readiness.go:212` `readinessGaugesOnce` | none | Not carried: rule packs register no readiness gauges |
| `processor/agentic-dispatch/metrics.go:66` `nilOnce` | none | Not carried: agentic domain, separated at tier 0 (#8) |
| `processor/agentic-{governance,loop,model,tools}/metrics.go` `metricsOnce` (`:53`, `:76`, `:52`, `:62`) | none | Not carried: agentic domain, separated at tier 0 (#8) |

`graph/clustering/metrics.go` (pin) has no `sync.Once`, but #68 named it because it ignores the registration
results. Its ledger row is `defer-exclude` (tier 2, #485); `graph/clustering` registers no collector today.

## Open pull requests that could add a site

- #940, `internal/maxdelivery`: the pin's `observer.go:148-154` registers three counter vectors through the
  `Register*` methods SemEngine no longer has, with no `sync.Once`. Its port uses `RegisterOrGet` by necessity;
  whether it keeps the returned collectors is that pull request's review.
- #939, `composition/cli`: no `sync.Once` and no metric registration under the pin's `composition` or `cmd`.
