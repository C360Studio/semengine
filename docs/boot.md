# Booting SemEngine from your own main

This page is for a developer writing the `main` of a program that runs SemEngine: the code that loads a configuration,
connects to NATS and starts the services and components. SemEngine gives you the parts. Your `main` calls them in
order, and some mistakes in that order produce no error. This page lists the order, what each step reads, and what
happens when you skip it.

The order below is the one the smoke test runs (`runStack` in `internal/smoke/stack_integration_test.go`). That test is
the tested reference for the order; if this page and the test disagree on it, the test is right. One difference is
meant: the test gives its NATS client no metrics registry, and your program should (step 2).

Terms used here:

- **The file configuration** is the `*config.Config` you load from a file. It is what you wrote.
- **The effective configuration** is `mgr.GetConfig().Get()` after `config.Manager.Start`. It is what the deployment
  runs: the file's content, or the stored content when the stored copy wins. Start never changes the file
  configuration you passed in.
- **The configuration bucket** is the NATS key-value bucket that holds the configuration between boots.
- **A stem** is the `platform.id` you declare. At the first boot `Start` adds a random suffix to it (`dep` becomes
  `dep-800dff`); the result is the platform ID the deployment uses from then on.

## The steps

| Step | Call | Reads which configuration |
| --- | --- | --- |
| 1 | Load the file; optionally `cfg.Validate()` | the file, just loaded |
| 2 | `natsclient.NewClient`, `Connect`, `WaitForConnection` | the file's NATS URLs, and the options step 1 returned |
| 3 | `config.NewConfigManager`, then `Start` | the file, compared with the bucket |
| 4 | `effective := mgr.GetConfig().Get()` | the effective configuration, from here on |
| 5 | `config.NewStreamsManager(client, logger).EnsureStreams(ctx, effective)` | effective |
| 6 | Register components, vocabulary and payload types | none |
| 7 | `service.RegisterAll(services)` | none |
| 8 | `manager.ConfigureFromServices(effective.Services, deps)` | effective, with `deps.Platform` and `deps.BootConfig` from it |
| 9 | Optional and conditional calls, including the rule config manager's `Start` | none |
| 10 | `manager.StartAll(ctx)` | none |
| 11 | Teardown: the rule config manager's `Stop` if used, `StopAll`, then the configuration manager's `Stop`, then the client's `Close` | none |

Use the effective configuration for every step from 4 on. The file configuration is still the stem and the file's
services after `Start`, so a step that reads it runs on something the deployment did not adopt.

### 1. Load the file

`config.NewLoader().LoadFromBytes` (or a file loader) returns the file configuration. `cfg.Validate()` is optional:
`Start` validates as well, so calling it only moves the error earlier and makes it clearer. If you skip it, a bad
file fails at step 3 instead.

To let the file say how to log in to NATS, or to use TLS, load it with `LoadFileWithNATSOptions` or
`LoadFromBytesWithNATSOptions`. They accept `nats.credentials_file`, `nats.nkey_seed_file`, `nats.token_file` and
`nats.tls`, and return the client options that apply them; pass those options to `NewClient` in step 2. If you drop them,
the program connects without the login and without TLS. [config/README.md](../config/README.md#logging-in-to-nats-and-tls)
describes each key. `LoadFile` and `LoadFromBytes` refuse all four, naming the key.

Every load refuses `nats.username`, `password`, `token`, `max_reconnects` and `reconnect_wait`. You build those into the
NATS client in step 2 with `natsclient` options. A credential written inside a server URL is accepted, and step 3 does
not store it. A bucket written by v0.1.0-alpha.22 or earlier can still hold one:
[config/README.md](../config/README.md#server-urls-stay-out-of-the-bucket) says how to remove it.

### 2. Connect, and wait for the connection

Create the client, call `Connect`, then `WaitForConnection`. `Connect` opens the connection and returns its error;
`WaitForConnection` then checks, under its context, that the client still reports itself connected
(`natsclient/client.go`). Every later step uses the connection.

The client's defaults are to reconnect forever, two seconds apart (`NewClient` in `natsclient/client.go`). After a
broker restart, watches can take a while to resume. How long is up to nats.go and is not promised, so this page states
no time. A program that would rather exit than wait out a long outage sets `natsclient.WithConnectionLossTimeout` and a
callback (`natsclient/options.go:50-62`); the callback only signals, and your `main` decides what to do.

**Create the metrics registry before the client, and give the client the same one step 8 gets:**
`natsclient.WithMetrics(registry)`. A client built without it works, and logs nothing about the omission, but these are
missing from `/metrics`:

- every `semengine_jetstream_*` series: stream and consumer state, and failed JetStream operations;
- `semengine_nats_server_refusals_total`: the publishes and subscriptions the server refused, such as one the NATS user
  has no permission for;
- `semengine_nats_direct_read_fallbacks_total`: the reads of an entity's incoming edges that walked the whole index
  because the server declined the fast read ([graph-index](../processor/graph-index/README.md#query-verbs)). The answer
  is the same, only slower, so without the counter the one sign is a log line at Debug.

A counter with labels has no series until it first counts something.

**Set `max_pending: 536870912` (512 MiB) in the NATS server's configuration.** nats-server's default is 64 MiB, and a
warm restart over a stored graph needs more. At boot every graph reader that follows a whole bucket replays it, at the
same time as the others and over the one connection:

| Bucket | Readers |
| --- | --- |
| `ENTITY_STATES` | graph-lexical, graph-clustering, graph-index-spatial, graph-index-temporal, the websocket output's view, graph-ingest's boot sweep |
| `ENTITY_STATES`, keys only | graph-index, graph-embedding, each rule pack with an entity input |
| `EMBEDDING_INDEX` | graph-embedding's worker and its vector cache |
| `COMMUNITY_INDEX` | graph-query's community view |

graph-embedding also scans `EMBEDDING_INDEX` once while it starts, and finishes before its two readers of that bucket
begin. The optional `storage-observability` service is not a graph reader but follows the whole `STORAGE_REPORT` bucket:
count it as one more reader if you enable it.

The server lets each replay run up to about one flow-control window ahead of the reader. When the bytes waiting on a
connection pass `max_pending`, the server closes it as a slow consumer and logs
`Slow Consumer Detected: MaxPending of 67108864 Exceeded`. A component whose `Start` runs while the connection is down
fails with `not connected to NATS`, and so does the boot.

The bytes waiting grow with the number of readers, not with the size of the store. As an estimate, allow 40 MB for each
reader: 512 MiB then covers thirteen, and the table has eleven without rule packs. Add your rule packs with an entity
input, and set a higher value when you pass thirteen. The estimate comes from measurements and is not a promise of
nats-server's. On nats-server 2.15.0 one reader alone peaked at 33 to 47 MB, and ten at once at about 344 MB, at both
230 MB and 460 MB stored. On 2.15.4 all eleven, over 181 MB stored, peaked at about 166 MB; no rule pack ran.
`TestSmoke_WarmRestartOverALargeStore` restarts a stack without graph-embedding or a rule pack over 134 MB with this
setting.

**Decide whether to set `sync_interval: always` there too.** Without it, a power cut on the NATS host can lose
acknowledged work and leave the graph wrong with no sign. With it, writes are much slower. A device whose data exists
nowhere else should turn it on; [When the NATS host loses power](power-loss.md) has the cost and the recovery steps.

### 3. Start the configuration manager

`config.NewConfigManager(cfg, client, logger)` then `Start(ctx)`. `Start` opens the configuration bucket, which is
named from the declared `platform.org` and stem, and decides which copy wins:

- First boot: the file is written to the bucket, and the stem gets its suffix.
- Later boots: a file whose `version` is newer than the bucket's is written, and the stored services, components and
  model registry it does not have are removed, with one warning that names them. Before you raise `version`, copy into
  the file any component that was added while the program ran. A file with an older version loses and is logged as a
  warning. A file with an equal version also loses, logged only at debug level: if
  you edit the file and never raise `version`, the edits are ignored without a warning. That includes a correction a new
  release asks for in a `components` or `model_registry` entry: correct the file and raise its `version`. Otherwise
  the stored entry still applies, and a stored value the new release refuses stops the boot; in a disabled component
  that can be as late as the day you enable it. The full table is in
  [config/README.md](../config/README.md#the-configuration-manager).

A program that stores rules in the configuration bucket and applies them to a running rule processor (see step 9)
builds a `rule.ConfigManager` first, with `rule.NewConfigManager("<pack_id>", logger)`, one for each pack that reloads.
Write the pack ID as a constant equal to the pack's `pack_id`: the effective configuration is known only after `Start`,
which is too late to register a family. It passes each key family here:
`config.NewConfigManager(cfg, client, logger, config.WithKeyFamily(rules.KeyFamily()))`. The family has to be
registered before `Start`, because `Start` opens the watch of each registered family. Without it, step 9's call
waits for a set that never arrives.

Start comes before step 4 because the effective platform ID exists only after it. Before `Start`, `GetConfig()`
still holds the declared stem, so a `deps.Platform` built then would pass for the deployment's own and every entity
would be written under the stem; the next correctly ordered boot mints the suffix, and everything written so far
belongs to another authority. Step 8 therefore refuses a `deps.Platform` with either field set until `Start` has
succeeded. Install the `Stop` call before you
call `Start`, so a failed start can still clean up.

`Start` runs once. A `config.Manager` and a `service.Manager` each start once per process; to start again, build a new
one, or restart the process.

Component writes (`PutComponentToKV`, `DeleteComponentFromKV`) made after this step and before step 4 land in this
boot. Step 4 takes the one copy that steps 5 and 8 use, so a write made after step 4 is stored for the next boot only. A
program that adds components while it boots adds them before step 4.

### 4. Read the effective configuration

`effective := mgr.GetConfig().Get()`. This is the copy to pass on, and you take it once: the configuration manager keeps
applying stored changes, so a second call can return something else. Step 3 replaced the platform ID in a copy inside the
manager, so your `cfg.Platform.ID` still holds the stem while `effective.Platform.ID` holds the minted ID
(`applyEffectivePlatformID` in `config/manager.go`).

A program that changes settings for this run only, such as a port given on its command line, changes them in
`effective`, before step 5. Nothing writes them to the bucket.

A program that does not run `config.Manager`, such as a separate producer of entity IDs, reads the minted ID from the
`platform_identity` key of the configuration bucket: a JSON object with exactly the fields `org`, `stem` and `id`. See
[Platform identity](../config/README.md#platform-identity).

### 5. Create the streams

`EnsureStreams(ctx, effective)` creates the JetStream streams the configuration declares. If you skip it, a component
that consumes a stream waits for the stream and then fails its start: graph-ingest polls 30 times, with growing pauses,
and returns `stream ... not available: retry failed after 30 attempts` (`waitForStream` in
`processor/graph-ingest/consume.go`). By the constants that adds up to about 47 seconds. A composition with no
consuming component boots, and its health publishes to the missing stream fail quietly (a debug log line and a
counter).

### 6. Register components, vocabulary and payload types

Three registrations, all in your `main` and all before step 8:

- Components: build `component.NewRegistry()` and call each component package's `Register`. An enabled component whose
  factory you did not register makes the boot fail, and the error names every such component
  (`initialize` in `service/component_manager.go`).
- Vocabulary: call `vocabulary.Register` for your own predicates (names and label predicates) before the components
  that read them are built. The text and name indexes read the label predicates once, when each component is
  constructed or started (`graph/entitytext/text.go:38-41`). A predicate registered later is not seen: name lookup and
  text search miss your names, with no error and no log line. If your vocabulary registers from an `init` function in a
  package you import, the import is enough.
- Payload types: build `payloadregistry.New()`, then call `message.RegisterPayloads` and your own packages'
  `RegisterPayloads`. If you pass no registry, graph-ingest refuses to construct (`CreateGraphIngest` in
  `processor/graph-ingest/component.go`), and so does the object store when it has inputs. If you set
  `enable_hierarchy`, also register `inference.RegisterPayloads`; its absence is refused at construction, naming the
  fix. If you use `pkg/lifecycle`, also register `lifecycle.RegisterPayloads`: every lifecycle entity is created with
  its type, and without it graph-ingest refuses each first `Create` with `message_type_unregistered`, naming the call.
  A message whose type you did not register is not a boot error: it is counted and logged at run time, once per
  message.

### 7. Register the services

`service.NewServiceRegistry()` and `service.RegisterAll(services)` offer every built-in service. Then
`service.NewServiceManager(services)`. If you skip registration, the configured services have no constructor, and a
composition whose component-manager has none is refused.

### 8. Compose, with the effective copies

```go
if err := manager.ConfigureFromServices(effective.Services, &service.Dependencies{
    NATSClient:        client,
    MetricsRegistry:   registry, // the one the NATS client got in step 2
    Logger:            logger,
    Platform:          types.PlatformMeta{Org: effective.Platform.Org, Platform: effective.Platform.ID},
    Manager:           mgr,
    BootConfig:        effective,
    ComponentRegistry: components,
    PayloadRegistry:   payloads,
}); err != nil {
    return err
}
```

Three values here are easy to take from the wrong copy:

- `deps.Platform` must be built from the effective configuration. If it holds a pair other than the one the
  configuration manager holds (for example the stem instead of the minted ID, or another org), `ConfigureFromServices`
  fails with an invalid error that names both pairs, and no component is built. A `deps.Platform` with both fields
  empty is not refused here; a component that needs one, such as graph-ingest, refuses it when it is built
  (`processor/graph-ingest/component.go:280`). The refusal is in `service/component_manager.go`, in
  `checkPlatform`.
- Step 3's `Start` must have succeeded first. A `deps.Platform` with either field set over a configuration manager
  that has not started (`config.Manager.Started` is false) is refused with an invalid error naming
  `config.Manager.Start`, and no component is built.
- `effective.Services`, not `cfg.Services`. The component manager reads the effective components, so passing the
  file's services runs the file's services next to the effective components. Nothing checks this for you.
- `deps.BootConfig` is `effective`, the same copy. The components and the server TLS settings, which
  the main listener, the metrics server and the websocket output apply, come from it. If
  you leave it out, they come from the configuration manager as it is when step 8 runs, so an edit stored since step 4
  starts components that do not match the streams and services. A `BootConfig` with a platform other than the
  configuration manager's, or one that `config.Config.Validate` refuses, makes `ConfigureFromServices` fail before any
  component is built. A matching platform does not show that the copy is current: where the stored platform ID equals the
  file's, the file's settings pass and run. A service constructor you write yourself reads `deps.BootConfig` too, not
  `deps.Manager`.

`deps.Manager` stays live: `/health` reports whether stored changes still reach the process, and `/services` compares the
running services with the stored ones. A setting of an enabled service that you changed in `effective` for this run only
therefore shows under `pending_service_changes`, with `restart_required` true, for as long as the stored value differs.

Nothing is composed unless every constructor succeeds.

The default ports are fixed, and by default they bind every network interface: the main listener is `http_port`,
default 8080 (`service/service_manager.go:169-170`), and metrics is on at 9090 unless the `metrics` service config sets
`"enabled": false` (`service/service_configs.go:90`). A second process on one host fails to bind. The service
manager has no way to ask for a free port, so set the ports in the configuration.

To bind the main listener to one address, set `http_host` in the `service-manager` config to an IP address, such as
`127.0.0.1`. To bind the metrics listener to one, set `host` in the `metrics` config, beside `port`. The health
listener (step 9) has no such setting and always binds every interface.

With `security.tls.server` enabled, the main listener answers over `https` only, and only clients with a certificate
where the block requires one. `StartAll` (step 10) loads the block and fails when it cannot be applied. The health
listener stays plain, so a probe without a certificate can read `/healthz` and `/readyz` there. With required client
certificates and no health listener, use a command probe against the main HTTPS port:
[service/README.md](../service/README.md#tls) has the table of probes by deployment.

### 9. Optional and conditional calls

Between step 8 and step 10:

- `manager.StartHealthListener(ctx, port)`: `/health`, `/healthz` and `/readyz` answer over plain HTTP while a slow
  start runs, such as step 5's wait. A second call is refused (`service/service_manager_http.go:145`).
- `manager.UseHTTPMiddleware(...)`: before `StartAll` (`service/service_manager_http.go:46`).
- `service.ConfigureRulePackMutations(manager)`: after `ConfigureFromServices` and before `StartAll`; without it, no
  rule-pack component receives its mutation client (`service/rule_pack_bind.go:76-79`).
- `rules.Start(ctx, processors)`, only for a program that registered the rule config manager's key family at step 3:
  after the configuration manager's `Start` (step 3) and `ConfigureFromServices` (step 8, which builds the rule
  processors), and before `StartAll`, so the processor has the stored rules before its own `Start`. It waits under `ctx`
  for the stored rules to be read completely, applies them and returns. Give it every rule processor: it binds the one
  that runs its pack, and fails, naming the packs, when none or several do. It fails too when the bucket holds rules
  stored with no pack ID by an earlier release, listing each key and the key it would have in this pack ([how to move
  them](../processor/rule/MIGRATION.md#from-an-earlier-semengine-release)). If a write to the pack's stored rules landed
  while step 3's `Start` was first reading them, it fails and names two sequence numbers: restart the process to take a
  fresh snapshot (see [config/README.md](../config/README.md#key-families)). A stored rule the processor refuses fails
  it too, naming the rule. A failed `Start` rolls back what it began. After a successful one, call `Stop` if a later
  boot step fails: `Stop` is what ends its worker. `main` gets the processors from the composition with
  `service.ComponentsImplementing[*rule.Processor](manager)` after step 8; it returns each built processor in start
  order.

  Reading the rules directly (`Processor.Rules`, `ApplyRules`) needs no config manager and no step of its own.

### 10. Start

`manager.StartAll(ctx)` starts the services in registration order, and the component manager starts the components. A
failed `StartAll` rolls back what it started. Call `StopAll` after a failure anyway: if the rollback itself failed,
`StopAll` runs it again (`StartAll` in `service/service_manager.go`). A second `StartAll` on the same manager returns
`errs.ErrAlreadyStarted`.

### 11. Tear down in reverse

Stop the rule config manager (`rules.Stop`) if you started one, then the services (`manager.StopAll`), then the
configuration manager (`mgr.Stop`), then close the client (`client.Close`). The rule config manager stops first so no
stored change reaches a processor that is shutting down; a change that arrives after the processor's `Stop` has begun
is refused in any case. Deferring each cleanup as soon as its object exists gives this order; for the configuration
manager that is right after `NewConfigManager`, before `Start`. The rule config manager is the exception: `StopAll` is
deferred only after `StartAll` succeeds, so a plain `defer rules.Stop` would run after it. Stop the rule config manager
in the same deferred function, first, as the sketch below does. Give each a context that has not
ended; `Stop` needs one even when the run context is done.

## A short sketch, in the same order

```go
cfg, natsOptions, err := config.NewLoader().LoadFromBytesWithNATSOptions(raw) // 1
if err != nil {
    return err
}
if err := cfg.Validate(); err != nil { // 1, optional
    return err
}

registry := metric.NewMetricsRegistry() // 2; step 8 passes the same one as MetricsRegistry
client, err := natsclient.NewClient(strings.Join(cfg.NATS.URLs, ","), // 2; natsOptions: the file's login and TLS
    append(natsOptions, natsclient.WithLogger(logger), natsclient.WithMetrics(registry))...)
if err != nil {
    return err
}
defer closeClient(client) // 11, last
if err := client.Connect(ctx); err != nil {
    return err
}
if err := client.WaitForConnection(ctx); err != nil {
    return err
}

mgr, err := config.NewConfigManager(cfg, client, logger) // 3
if err != nil {
    return err
}
defer stopManager(mgr) // 11, second to last; before Start, so a failed Start can still clean up
if err := mgr.Start(ctx); err != nil {
    return err
}
effective := mgr.GetConfig().Get() // 4

if err := config.NewStreamsManager(client, logger).EnsureStreams(ctx, effective); err != nil { // 5
    return err
}

components := component.NewRegistry() // 6: components, vocabulary, payloads
payloads := payloadregistry.New()
if err := message.RegisterPayloads(payloads); err != nil {
    return err
}
// ... register each component package, vocabulary.Register(...), your own payload types ...

services := service.NewServiceRegistry() // 7
if err := service.RegisterAll(services); err != nil {
    return err
}
manager := service.NewServiceManager(services)
if err := manager.ConfigureFromServices(effective.Services, &service.Dependencies{ // 8
    NATSClient:        client,
    MetricsRegistry:   registry,
    Logger:            logger,
    Platform:          types.PlatformMeta{Org: effective.Platform.Org, Platform: effective.Platform.ID},
    Manager:           mgr,
    BootConfig:        effective,
    ComponentRegistry: components,
    PayloadRegistry:   payloads,
}); err != nil {
    return err
}
// 9: optional calls
if err := manager.StartAll(ctx); err != nil { // 10
    stopServices(manager)
    return err
}
defer stopServices(manager) // 11, first
```

A program that stores rules adds three lines to the sketch: `rules, err := rule.NewConfigManager("<pack_id>", logger)` and
`config.WithKeyFamily(rules.KeyFamily())` in step 3, and a call in step 9. The call, and teardown that stops it before
the services, look like this:

```go
// 9, after ConfigureFromServices has built the processors, and before StartAll
if err := rules.Start(ctx, service.ComponentsImplementing[*rule.Processor](manager)); err != nil {
    return err // a failed Start rolled back what it began
}
if err := manager.StartAll(ctx); err != nil { // 10
    stopRules(rules) // 11: before the services
    stopServices(manager)
    return err
}
defer func() { // 11: the rule config manager first, then the services
    stopRules(rules)
    stopServices(manager)
}()
```

`stopRules` stands for `rules.Stop` with a context that has not ended, like the others. If `StartAll` fails, or any
later boot step you add after `rules.Start` fails, call it before returning: `rules.Start` has already started its
worker.

`closeClient`, `stopManager` and `stopServices` stand for a call with a context that has not ended; the smoke test
calls them `stop`.

## What each skipped step looks like

| Skipped or wrong | What you see | Found out |
| --- | --- | --- |
| Step 2, the options step 1 returned | the client connects without the file's login and TLS: a server that requires them refuses it, and one that does not accepts it | boot error, or nowhere |
| Step 2, `natsclient.WithMetrics` | the client's metrics are missing from `/metrics` | nowhere |
| Step 5, streams | graph-ingest's start fails after about 47 s | boot error |
| Step 6, component not registered | the boot fails, naming every such component | boot error |
| Step 6, no payload registry | graph-ingest or the object store refuses to build | boot error |
| Step 6, product payload type missing | each message is counted and logged as refused | run time, per message |
| Step 6, vocabulary registered late | name lookup and text search miss your names | nowhere |
| Step 8, `deps.Platform` from the file, where its ID is not the stored one | `ConfigureFromServices` fails, naming both pairs | boot error |
| Step 3 skipped, or run after step 8 | `ConfigureFromServices` fails, naming `config.Manager.Start` | boot error |
| Step 8, `cfg.Services` instead of effective | the file's services run | nowhere |
| Step 8, `deps.BootConfig` left out | an edit stored since step 4 reaches the components and not the streams or services | nowhere |
| Step 8, `deps.BootConfig` from the file, where its platform ID is not the stored one | `ConfigureFromServices` fails, naming both pairs | boot error |
| Step 8, `deps.BootConfig` from the file, where the IDs are equal | the file's components and TLS settings run | nowhere |
| Step 3, file edited, `version` not raised | the stored configuration keeps winning | debug log |
| Step 3, `version` raised, a component added at run time not copied into the file | it is removed from the stored configuration | warning that names it |
| Step 3, rule key family not registered | step 9's `rules.Start` waits for the rules until its context ends | boot error |
| Step 9, a write to the pack's stored rules during their first read | `rules.Start` fails, naming two sequences | boot error |
| Step 9, the bucket holds rules stored with no pack ID | `rules.Start` fails, listing each key and its key in this pack | boot error |
| Step 11, rule config manager stopped after the services | a stored change can reach a stopping processor and is refused | nowhere |
| Step 8, default ports in use twice | the second process fails to bind | boot error |
