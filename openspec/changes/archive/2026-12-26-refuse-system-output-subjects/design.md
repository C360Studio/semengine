# Design: refuse-system-output-subjects

Premises are at base `17bd6116`. Probes ran on 2026-12-26 with nats-server 2.15.3; code and output are in
`notes/probes.md`.

## Context

- `component/port_resolver.go:17` (`resolveAndProjectPort`) resolves a port for one direction. `PortDefinition.Resolve`,
  `Port.Facts`, the decoding of a `ports` block (`component/ports.go`, `PortConfig.UnmarshalJSON`) and the registry's
  capture of a built component's ports (`component/registry.go`, `cloneAndProjectPorts`) all pass through it.
- It already refuses per direction (`external` on an output, `import` on an output) and knows a port's NATS subjects
  (`PortFacts.NATSSubjects`).
- `config/streams.go:352` decodes each enabled component's `ports` block when the configuration is validated, so a
  refusal there stops the configuration before `EnsureStreams` creates a stream.
- Two components here publish on a configured output subject: the rule processor (`processor/rule/publisher.go:155`) and
  the object store (`storage/objectstore/component.go:197`). Neither fills a wildcard at the start of it. The other
  components' request outputs are fixed.
- `composition/analyze.go:281` refuses a malformed subject, and `internal/graphmutation/port.go` decides that a port on
  `graph.mutation.` which is not the required request port refuses the composition.

What the probes showed for a `rule_events` port, after one firing:

| Port | Result |
| --- | --- |
| `nats`, `$KV.PROBE_X.evt` | the key holds the notification |
| `jetstream`, `$KV.PROBE_X.evt` | the same |
| `nats`, `$O.PROBE_O.M.<name>` | the object can no longer be read |
| `nats` and `jetstream`, `$JS.API.STREAM.PURGE.KV_PROBE_X`; `jetstream`, `$JS.API.STREAM.DELETE.KV_PROBE_X` | the bucket keeps its key |
| `nats`, `graph.mutation.entity.delete` (offline) | already refused, `connection_pattern_error` |
| `nats`, `a..b` (offline) | already refused, `malformed_subject` |
| `jetstream`, `$KV.ENTITY_STATES.a`, its `stream_name` a declared ordinary stream (offline) | accepted |

The probes of #1154 add `$JS.<domain>.API.$KV.<bucket>.<key>`, which is stored on a server with that JetStream domain.

## Goals / Non-Goals

Goals: no configured output port writes a bucket; the error says which port and why.

Non-goals: input ports; an explicit `streams` entry on a bucket's subject, which captures messages and sends none; a
component whose code publishes on a subject no port declares; a server that maps another subject onto a bucket.

## Decisions

### D1. Which subjects

- **(a) Every subject that starts with `$` (recommended).** One prefix test, and the same rule a rule author meets.
- (b) `$KV`, `$O` and the domain form. The probes found no harm from the `$JS.API` requests tried, so (a) refuses more
  than is shown to be harmful. But #1147's own list missed `$O`, and a list is wrong again at the next name.

Only the start is tested. `a.$KV.b` and `KV.x` stay accepted, and a wildcard at the start, such as `*.PROBE_X.evt`, is
sent as that literal text.

### D2. Request ports

- **(a) Refuse them too (recommended).** A request adds a reply address and still targets the declared
  subject. The probes did not test a request port separately. The same prefix check covers all three kinds.
- (b) Leave `nats-request` open, so that a product can declare a request to NATS itself. It leaves the hole for a
  product component that sends on such a port. No component here does.

### D3. Where

- **(a) In `resolveAndProjectPort` (recommended).** Configuration validation rejects a bad port in an enabled
  component's `ports` block before `EnsureStreams`. The offline check reports that error as `config_invalid` and
  `port_declaration_error`. A port declared only in Go is checked when the registry resolves the declaration or
  captures the built component's ports. At startup, streams may already exist by then.
- (b) A finding in `composition.Analyze`, beside `malformed_subject`. It would list every bad port at once, but needs an
  eighteenth finding type and runs after the streams are created (`docs/boot.md`, step 5 before the component manager).
- (c) In each component. Misses a product's own.

The prefix test is one line here and one in #1154's `processor/rule`. A shared helper would need an exported name or a
new package for it, so each keeps its own.

### Adopter seam

Someone who writes a configuration and knows none of this reads: the port's name, kind and field, the subject, that
subjects starting with `$` belong to NATS and can write a storage bucket, and to choose another subject. Nothing new is
exported and there is no setting.

### Tests

Named examples, not generated ones: the check reads one direction and one prefix, with no history. Each is seen to fail
first.

- `component`: each kind as an output with `$KV`, `$O`, `$JS.edge.API.$KV` and `$SYS`, and as the second subject of a
  `jetstream` port, is refused naming port, field and subject. The same subjects as inputs, and `KV.x`, `a.$KV.b` and
  `*.x` as outputs, are accepted.
- `composition`: the rule processor and the object store with such a port get one `port_declaration_error` each.
- `service`: a component manager given a product component whose Go code declares such a port refuses to build.

Port resolution needs no NATS connection. The tests above can prove the refusal without a running server.

## Risks / Trade-offs

- The offline check reports one mistake twice (`config_invalid` and `port_declaration_error`), as for other refused
  port values.
- With a candidate check compiled in, the unit tests and the integration tests of `processor`, `storage`, `service`,
  `gateway`, `output`, `config`, `composition` and `internal/smoke` passed, so nothing here relies on such a port.

## Migration Plan

No stored data changes. A stored configuration with such a port is refused at the next start; correct it first.
`component/README.md` and `config/README.md` say what is refused and what to use instead.

Merge order: none needed. #1154 and #1155 change other files, `docs/admission-ledger.yaml` apart.

## Open Questions

None beyond the decisions above.
