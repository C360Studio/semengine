# Component Package

The component model every SemEngine component builds on: factory registration, immutable port declarations, typed
ports, configuration schemas, and the lifecycle interface.

```go
import "github.com/c360studio/semengine/component"
```

## Overview

A **component** is one self-describing unit of a SemEngine process. There are five kinds: inputs (data sources),
processors (data transformers), outputs (data sinks), storage (persistence), and gateways (query surfaces). Each one
reports its ports, its health, and its data flow through the `Discoverable` interface. Its configuration schema,
description and version are not reported by the component: they live in its factory's `Registration`, the one place a
tool reads them (`ListFactories`).

The terms this README uses:

- **Factory**: a function that builds a component from its raw JSON configuration and a `Dependencies` value. It
  decodes the configuration and does no I/O; the component's I/O starts in `Start`.
- **Port declarer**: a function, registered beside the factory, that derives the component's ports from the same raw
  configuration without building anything. It lets a tool read a component's ports offline.
- **Declaration**: the immutable port shape of one component instance (its name, factory, ports, and the resources it
  holds exclusively). The `Registry` keeps declarations, never the live component.
- **Boot admission**: building each configured instance once at process start, checking that the ports the component
  reports equal the ports its declarer derives, and recording its declaration.
- **Sealing**: closing boot admission. After `SealComposition`, the `Registry` refuses to create or admit another
  component until the process starts again with a new `Registry`.
- **Component manager**: `service.ComponentManager`, which owns every live component and its lifecycle: it builds each
  configured instance once, starts the set (store providers first) and stops it in reverse start order: graph-ingest after
  every component but the store providers, so the others can write the graph until they have stopped.

## Registration

A component package exports a `Register(registry)` function instead of registering itself in `init()`. That function
makes one `registry.Register(component.Registration{...})` call per factory. The host creates a `Registry`, calls each
package's `Register`, and hands the registry to the component manager. The manager calls `CreateComponent` for each
enabled instance and then `SealComposition`.

Explicit registration keeps package imports free of side effects: a test builds a registry holding only the components
it needs, and the host decides what is registered and in which order. The cost is that a new component package must
be added to the host's list of `Register` calls.

## New component

Start a new component from the one of these three that matches its shape, not from graph-ingest, which is the least
typical component in the tree:

| Reference | Shape | Read it for |
| --- | --- | --- |
| `processor/graph-lexical` | A follower with query verbs: keeps a derived index of every entity through `graph/follower` and answers its own verbs | Following `ENTITY_STATES`, readiness, serving a verb from `graph.QueryVerbs()` |
| `processor/graph-index` | A follower with query verbs that writes its own catalog buckets | Owning a `graph/kvcatalog` bucket beside a follower, declared as a `kv-write` output in code (`ownedOutputs`) |
| `processor/graph-query` | A responder that keeps no store of its own and forwards to the components behind it | Classified request and reply, refusals passed on as they arrived |

Every component in the tree has the same parts. Check each one off:

- [ ] A `Config` struct, and its schema generated from it: `component.GenerateConfigSchema(reflect.TypeOf(Config{}))`.
      The default configuration carries a `ports` block (`*component.PortConfig`); ports never come from a scalar
      field.
- [ ] A factory that decodes the configuration with `component.DecodeConfig` (unknown keys and keys in another
      letter case refused, naming them), then applies defaults, then validates, and does no I/O.
- [ ] An exported `DeclarePorts`, given as the registration's `Ports`, that derives the ports from the same raw
      configuration; the ports the component reports equal the ones it declares.
- [ ] Every catalog bucket the component alone writes declared as a `KVWritePort` output from `DeclarePorts` and
      `OutputPorts`, whatever the configuration says, and a configuration listing `ports.outputs` refused; never
      `GRAPH_STATUS` or `RULE_STATE` ("Ports" below).
- [ ] A `component.Lifecycle` field, through which the component answers `Initialize`, `Start`, `Stop`, `Health` and
      `DataFlow` ("Lifecycle: the part every component shares" below).
- [ ] An exported `Register(*component.Registry) error`, and a `RegisterPayloads` in the package of any payload type it
      adds; no `init` registers anything.
- [ ] A follower: its default input is `follower.InputPort()` and `Validate` checks inputs with
      `follower.CheckInputs`; a zero `startup_attempts` and `startup_interval_ms` pass to `follower.Open` as zero, which
      takes the follower's default wait. Query verbs are served with `follower.ServeQueries`, storing the subscriptions
      before checking its error, and requests decoded with `graph.DecodeQueryRequest`. A query handler takes
      `follower.QueryPosition` after its request checks and before its first read, answers with `Position.Reply`, and
      refuses with `graph.InvalidQueryRequest` and `graph.InternalQueryError`.
- [ ] Reads of the graph by an admitted route (the `query-pattern` skill), entity writes through graph-ingest (the
      `entity-or-bucket` skill, "How to write an entity").
- [ ] Tests: the unknown-key refusal through the production JSON path, and the shared lifecycle floor
      (`internal/harness/lifecycletest`).

A component that does work also implements `LifecycleComponent`: `Initialize() error`, `Start(ctx) error` and
`Stop(ctx) error` beside `Discoverable`. `Start` and `Stop` refuse a nil context, and `Stop` joins the work `Start`
began. `AsLifecycleComponent` reports whether a `Discoverable` implements it.

### Lifecycle: the part every component shares

Writing that contract out for each component is repetitive and easy to get wrong, so `component.Lifecycle` implements
it once. (ADR-108 calls this the processor shell.) A component holds a `Lifecycle` as an unexported field and answers
`LifecycleComponent` and `Discoverable`'s `Health` and `DataFlow` with one-line calls to it:

- `Initialize()` marks the shell initialized and returns nil every time, with no I/O. `Start` before `Initialize` is
  refused.
- `Start(ctx, start, cleanup)` admits one `Start`. A failed `start` is rolled back through `cleanup`; a `cleanup` that
  fails stays for the next `Stop`.
- `Stop(ctx)` runs `cleanup`. It is safe before `Start` and safe to repeat.
- `Health(stuck...)` reports `stopped` when not running, `running` and healthy when running, and `degraded` with the
  stuck states joined by `"; "` when running with any. The status has the type `component.HealthState`, and these
  three words are its constants `HealthStopped`, `HealthRunning` and `HealthDegraded`: compare against a constant,
  never a spelled string.
- `DataFlow()` reports the counted inputs, their rates while running, and the time of the last one.
- `CountInput(bytes)` and `CountError()` add one input of that many bytes, or one error, to the counts.

The shell is running from the moment `start` returns nil until `cleanup` begins. `Health` and `DataFlow` may be called
at any time and never wait for a `Start` or `Stop` in progress. An error count never makes `Health` unhealthy; only a
stuck state does.

The component keeps the rest. Its `start` acquires its resources and creates the run context for its continuing work
(ending the context given to `Start` must stop nothing, ADR-113); its `cleanup` releases them in its own order, ends
that run context, and joins the work within `Stop`'s context. It decides which stuck states exist and passes them to
each `Health` call. It registers its own metrics, validates its configuration at construction, and, if it has a
`DebugStatus`, makes sure that does not wait for `Start` or `Stop`. The shell holds no context and no cancel function.

```go
type sensor struct {
    lifecycle       component.Lifecycle
    calibrationLost atomic.Bool // the sensor's one stuck state
    // ... the run context's cancel function and the worker's done channel
}

func (s *sensor) Initialize() error               { return s.lifecycle.Initialize() }
func (s *sensor) Start(ctx context.Context) error { return s.lifecycle.Start(ctx, s.start, s.cleanup) }
func (s *sensor) Stop(ctx context.Context) error  { return s.lifecycle.Stop(ctx) }
func (s *sensor) DataFlow() component.FlowMetrics { return s.lifecycle.DataFlow() }
func (s *sensor) Health() component.HealthStatus  {
    if s.calibrationLost.Load() {
        return s.lifecycle.Health("calibration lost")
    }
    return s.lifecycle.Health()
}

// receive is what the sensor's subscription calls for each reading.
func (s *sensor) receive(payload []byte) { s.lifecycle.CountInput(len(payload)) }
```

`start` and `cleanup` are the sensor's own functions; the complete, runnable version, with both written out, is
`ExampleLifecycle` in `lifecycle_example_test.go`. `component.Lifecycle` is framework API, offered to products built
on SemEngine: that example calls it as a product would, and `lifecycle_type_test.go` proves each rule above, including
that a component whose `start` runs its work under the `Start` context fails the lifecycle suite
(`internal/harness/lifecycletest`).

`FlowMetrics` carries two totals beside the rates: `Messages`, the input messages counted since construction, and
`Bytes`, their payload bytes. `DataFlow` reports them whether or not the component is running; the component manager
serves them as `data_flow.messages` and `data_flow.bytes`.

## core Concepts

### Discoverable Interface

Every component implements four methods:

```go
type Discoverable interface {
    InputPorts() []Port    // input port definitions
    OutputPorts() []Port   // output port definitions
    Health() HealthStatus  // current health status
    DataFlow() FlowMetrics // data flow metrics
}
```

A component's name, type, configuration schema, description and version are not methods: the name is the instance's
and the rest is in its factory's `Registration`.

### Dependencies

What the host passes to every factory:

```go
type Dependencies struct {
    NATSClient      *natsclient.Client        // required: CreateComponent refuses a nil client
    MetricsRegistry *metric.MetricsRegistry   // may be nil
    Logger          *slog.Logger              // may be nil; GetLogger falls back to slog.Default()
    Platform        types.PlatformMeta        // the deployment's organization and platform
    Security        security.Config           // platform-wide security configuration
    ModelRegistry   model.RegistryReader      // the model registry chosen at boot; may be nil
    PayloadRegistry *payloadregistry.Registry // may be nil; a component that decodes BaseMessage needs it
    StoreRegistry   *storeregistry.Registry   // the stores storage components provide, filled by the manager
}
```

`Dependencies` carries no lifecycle manager and no tool registry. A component that needs the lifecycle manager
(`pkg/lifecycle`) receives it from the host when it is registered or constructed. A contract test
(`internal/harness/contract/componentdeps_test.go`) fails if `component` comes to import, directly or through another
package, an agentic package, `graph` or a package under it, `internal/graphmutation`, `pkg/lifecycle`, or
`pkg/projection` other than `pkg/projection/contract`.

### Ports

A `Port` has a name, a direction, and a typed configuration (`Config`) that says what the port binds to:

```go
// Core NATS publish or subscribe
component.NATSPort{Subject: "data.output"}

// JetStream stream and its subjects
component.JetStreamPort{StreamName: "EVENTS", Subjects: []string{"events.>"}}

// KV bucket watch; no keys means every key
component.KVWatchPort{Bucket: "CONFIG", Keys: []string{"app.*"}}

// KV bucket write, with the payload type it writes
component.KVWritePort{
    Bucket:    "ENTITY_STATES",
    Interface: &component.InterfaceContract{Type: "graph.EntityState", Version: "v1"},
}

// Network listener
component.NetworkPort{Protocol: "udp", Host: "0.0.0.0", Port: 14550}
```

The other port types are `NATSRequestPort` (request and reply), `KVReadPort`, `HTTPClientPort`, `FilePort`,
`TimerPort`, `StoreReadPort` and `StoreProvidePort`, each in a `port_*.go` file.

An output port of kind `nats`, `jetstream` or `nats-request` may not name a subject that starts with `$`: NATS stores a
message sent to `$KV.<bucket>.<key>` in that bucket, so the component would write a bucket it may not own. A port in
an enabled component's `ports` block is refused when the configuration is validated, before any stream is created. A
port that only Go code declares is refused when the component is declared or built, when the streams may already exist.
To write a bucket of your own, write it through the key-value client and declare a `KVWritePort`; to change the graph,
use `pkg/projection.MutationClient`. An input port may listen on such a subject.

A component that writes a bucket of the framework KV catalog (`graph/kvcatalog`) declares each bucket it alone writes
as a `KVWritePort` output in code, from its port declarer and its `OutputPorts`, whatever its configuration says, and
refuses a configuration that lists `ports.outputs`. The composition check refuses a bucket that two components declare
they write, two instances of one component included, so a declaration is what lets it see a second writer.
`GRAPH_STATUS` and `RULE_STATE` are not declared: several components write each by design. graph-ingest, graph-index,
graph-clustering and graph-embedding follow this rule (`component-registration` spec).

## Registry

- `NewRegistry()` returns an empty registry.
- `Register(Registration)` registers a factory and its static metadata under `Registration.Name`, and keeps its own
  copy: a later change to the caller's value, its schema or its dependency list changes nothing registered. The one
  exception is a schema default (`PropertySchema.Default`) that is not a JSON value: the registry copies nil, a string,
  a bool, a number, a `[]string`, and a `[]any` or `map[string]any` holding these at any depth; a default of any other
  type is stored as is, so a pointer, slice or map it holds stays shared with the caller. It refuses
  a name `ValidateComponentName` refuses, a nil factory, a nil port declarer (`Ports`), a `Type` that is not one of the
  five `types.ComponentType` constants (`types.ComponentType.Validate`), and a name already registered.
- `ListFactories()` returns a copy of each registration's metadata, without its factory function; it returns no live
  component.
- `Declare(instanceName, config)` runs a factory's port declarer for one configured instance and returns its
  `Declaration`, without building the component. It refuses a component two of whose own network claims clash.
  Two `NetworkPort` claims clash when they have the same transport (UDP for the protocol `udp` in any letter case, TCP
  for every other protocol) and the same port, and either host is a wildcard (an unspecified address such as `0.0.0.0`
  or `::`), or both hosts are IP addresses naming one address (`::ffff:127.0.0.1` names `127.0.0.1`, and an IPv6
  zone is ignored, so `::1%lo0` names `::1`), or both hosts are the same text. Host names are not resolved:
  `localhost` beside `127.0.0.1` is admitted, and the bind at `Start` decides it. The refusal is of the invalid class
  and reads
  `resource conflict: component 'gateway' claims ws:0.0.0.0:8080, held by another of its ports as http:0.0.0.0:8080`,
  naming the later claim (inputs first, then outputs) and the earlier one.
- `CreateComponent(instanceName, config, deps, prepare)`, `SealComposition()` and `Snapshots()` exist for the component
  manager. `Snapshots()` returns a copy of every admitted `Declaration`, sorted by instance name; changing one changes
  nothing in the registry. A consumer creates and composes components through that manager; a direct call is not
  refused, but it bypasses the manager's bookkeeping. `CreateComponent` refuses a disabled instance, a nil
  `Dependencies.NATSClient`, a port declaration that differs from the ports the built component reports, an instance
  name already admitted, a network claim that clashes with one another instance holds or with another of its own (the
  rule under `Declare`), and any call after `SealComposition`. A refusal between components reads
  `resource conflict: component 'second' claims tcp:127.0.0.1:8080, held by component 'first' as tcp:0.0.0.0:8080`,
  naming the first holder in instance-name order when several clash. `prepare` may be nil.

### Decoding a configuration

`DecodeConfig(rawConfig, target)` is how a component factory or port declarer decodes its configuration: decode, then
apply defaults, then validate. It refuses, with an error of the invalid class, a nil or non-pointer target, a key that
matches a field only in letter case (`"Workers"` for `workers`; the error names both spellings), a key the target does
not define, a value of the wrong type, and data after the first value. An empty configuration leaves the target as it
is.

`DecodeConfig` does not run `ValidateFactoryConfig`, the check of a configuration's size, nesting depth, array length,
string and key length, control characters, numbers a `float64` cannot hold, and data after the first JSON value:
`CreateComponent` and `Declare` run it before they call a factory or declarer. Code that decodes a configuration outside
the registry calls `ValidateFactoryConfig` first. Nor does `DecodeConfig` run the target's own `Validate`, which the
caller runs once its defaults are applied.

The letter-case check follows struct fields, pointers and map values only. Inside a slice or array, an embedded
struct's promoted fields, or a value that decodes itself (a port definition under `ports`, for example), a key in
another letter case is matched to its field as `encoding/json` always matches it, and is not refused.

### Types

#### `Factory`

```go
type Factory func(rawConfig json.RawMessage, deps Dependencies) (Discoverable, error)
```

Factory function signature for component creation.

### Errors

Every refusal from `Register` is a `pkg/errs` error of the invalid class, and its message names the factory:

```go
err := registry.Register(registration)
if errs.IsInvalid(err) {
    // The name, factory, port declarer or type is refused, or the name is already registered.
}
```

`CreateComponent` wraps a factory's own error with `errs.Wrap`, so its class is the one the factory chose.

### Concurrency

Every `Registry` method is safe for concurrent use; one read-write mutex guards the factories, the declarations and the
sealed flag. A factory and a port declarer run without that mutex held. Sealing stops `CreateComponent`; it does not
stop `Register`.

## Testing

- Build a registry per test with `NewRegistry()` and register only the components the test needs; no registry is
  process-global.
- A test in this module that needs NATS opens a server through `internal/harness/natsfixture` (`natsfixture.Open`).
- Test a component through its `Discoverable` and `LifecycleComponent` methods, not its private fields.

## Architecture Decisions

### Explicit Registration vs init()

**Decision**: Use explicit Register() functions

**Rationale**:

- **Testability**: Can create isolated registries without global state
- **Explicitness**: Clear component dependency graph in the host's list of `Register` calls
- **Control**: Application controls what gets registered and when
- **No side effects**: Package imports don't modify global state
- **Deterministic**: Registration order is explicit and controllable

**Tradeoffs**:

- Requires the host to keep a list of `Register` calls
- Registration must be explicitly called in main()
- New components must be added to the host's list of `Register` calls

### Dependency Injection via Struct

**Decision**: Use Dependencies struct

**Rationale**:

- Avoids parameter proliferation
- Easy to add dependencies without breaking factories
- Enables testing with mock dependencies
- Follows service architecture patterns

### Factory Pattern

**Decision**: Components parse their own configuration

**Rationale**:

- Enables flexible validation per component
- Matches service constructor patterns
- Centralizes configuration knowledge in component packages

## Related packages

- [types](../types): `ComponentConfig`, `ComponentType` (with `Validate`) and `PlatformMeta`
- [natsclient](../natsclient): the NATS client in `Dependencies`
- [metric](../metric): the metrics registry in `Dependencies`
- [payloadregistry](../payloadregistry): payload decoding for components that read `BaseMessage`
- [storage/storeregistry](../storage/storeregistry): the stores components share

`componentregistry` (a host's list of `Register` calls) is not yet in SemEngine; each host writes its own.
