# Probe: what nats.go does with a context that has no deadline

Run on 2026-12-17 with `nats.go` v1.56.0 and `nats-server` v2.15.3, the versions in `go.mod`. An in-process server ran
without JetStream, and a subscription on `$JS.API.>` that never replied stood in for a slow broker.

| Call | Context | Result |
| --- | --- | --- |
| `nc.FlushWithContext` | `t.Context()` | `nats.ErrNoDeadlineContext` at once |
| `nc.FlushWithContext` | an hour from `t.Context()` | nil |
| `js.AccountInfo`, handle from `jetstream.New(nc)` | `t.Context()` | `context deadline exceeded` after 5.000 s |
| `js.AccountInfo`, handle with `WithDefaultTimeout(200ms)` | `t.Context()` | `context deadline exceeded` after 0.201 s |
| `js.AccountInfo`, handle from `jetstream.New(nc)` | 8 s from `t.Context()` | `context deadline exceeded` after 8.001 s |

Source: `jetstream/jetstream.go` `wrapContextWithoutDeadline` (line 1277) and `defaultAPITimeout` (line 461);
`context.go` `FlushWithContext` (line 177).
