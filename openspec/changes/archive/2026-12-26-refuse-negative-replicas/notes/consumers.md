# Notes: what was read and run for the proposal

## Consumers, default branches on 2026-12-26

Every `.go`, `.json`, `.yaml`, `.yml` and `.md` file was searched, in any letter case, for `replicas` followed by `:` or
`=`. No value found is negative. The table lists what sets a stream's count.

| Consumer | Commit | `replicas` of a stream |
| --- | --- | --- |
| semsource | `ade27262` | `1`, in `cmd/semsource/run.go:1019` and three tests |
| semconnect | `d0d06e00` | `1` by default, on a port built in Go (`gateway/cs-api/config.go:170`); its JSON matches are recorded server output |
| semteams | `6d329c7f` | `1`, in `internal/agentic/tools/outcomes.go:256` |
| semboids | `b152b66d` | `1`, in `configs/flock.json:24` |
| semmachina | `4812ac1d` | none; it sets the count of its own object store |
| boxbotix/bbops | `c24bc2e3` | `1`, in `configs/bbops.json:27` |

## Today, run at `c2e72891`

A temporary test in package `config`, compiled in with `go test -overlay`, on one stream with every bound declared.
Ordinary and archival streams gave the same results.

| `replicas` in the entry | `Validate` | Copies in the stream configuration built | With an output port that sets `replicas: 3` |
| --- | --- | --- | --- |
| `-2`, `-1` | accepted | 1 | refused, `has no replicas` |
| `0` | accepted | 1 | refused, `has no replicas` |
| `1` | accepted | 1 | refused, `has replicas 1` |
| `3` | accepted | 3 | accepted |

A port that sets `replicas: -2` is refused: `field "replicas" must not be negative`.
