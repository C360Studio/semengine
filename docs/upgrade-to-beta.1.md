# Upgrading from v0.1.0-alpha.16 to v0.1.0-beta.1

For a developer or operator who moves a product built on SemEngine to `v0.1.0-beta.1`. It lists what you change, in what
order, and what you see if you do not. You can go from `v0.1.0-alpha.16` straight to beta.1; no tag in between has to
run.

- **On a later alpha,** skip the tables up to and including your tag, and the entries marked with them.
- **On an earlier alpha,** first read the
  [release notes](https://github.com/C360Studio/semengine/releases) from the tag after yours to `v0.1.0-alpha.16`.
- **On SemStreams,** read the `MIGRATION.md` of each package you use, such as
  [the rule processor's](../processor/rule/MIGRATION.md) and [graph-query's](../processor/graph-query/MIGRATION.md).

The *configuration bucket* below is the NATS key-value bucket `semengine_config_<org>_<stem>`, in which SemEngine stores
your configuration. `<org>` and `<stem>` are the `platform.org` and `platform.id` your file declares.

## Changes that fail without a clear error

Your program builds and starts, and does something else than before. Check each one, even if everything looks fine.

| Since | Who is affected | What happens | What to do |
| --- | --- | --- | --- |
| alpha.19 | A `model_registry` that relies on `defaults.model` for a capability with no entry in `capabilities` | `Registry.Resolve` returns `""`, and `ResolveCapabilityTimeout` your own default. No signature changed. `ResolveEndpoint` does return an error | Add an entry in `capabilities` for every capability you use, and [raise `version`](#order-of-the-rollout) |
| alpha.21 | A NATS user limited to listed subjects | Incoming-edge queries, and what is built on them, fail after 5 s. Only the client's log names the refused subject | Allow publishing to `$JS.API.DIRECT.GET.KV_INCOMING_INDEX` |
| alpha.21 | Dashboards, alerts and scripts that read one of seven metrics | The old series are gone; a panel is empty and an alert never fires | Use the [new names](#metrics) |
| alpha.22 | The same, for three rule metrics | One series for each rule pack instead of a total, so an alert on a limit can stop firing | Add `sum without (pack_id) (...)` ([details](../processor/rule/MIGRATION.md#v010-alpha22-three-metrics-gain-the-pack_id-label)) |
| alpha.21 | A `security` block with a misspelled key | The setting was off until now. The start is refused; once you correct the key, the setting is on | Before you correct it, check that your clients are ready for it |
| alpha.21 | A Go caller that passes `workqueue` in `StreamAutoCreateConfig.Retention` | It got a `limits` stream. A stream created from now on deletes each message once it is acknowledged | Pass `limits` if you relied on the messages staying |
| alpha.21 | Stored rules moved to a mistyped pack ID | The start succeeds and the rule never runs | Compare the pack IDs, as [the steps](../processor/rule/MIGRATION.md#v010-alpha21-stored-rules-are-keyed-by-pack) say |
| alpha.22 | `searchGraph` or `mergedSearch` with an embedding service that takes over 4 s | The answer is the word search alone, with `merge` not honoured. A higher `query_timeout_ms` no longer helps | Watch `semengine_graph_query_search_merge_failed_total`; use a faster embedding service |
| alpha.22 | Every graph-ingest | A failed input is retried after 5 s, then 30 s, no longer at once. Until it succeeds or is given up, about 35 s by default, graph-ingest is not ready | Allow for it in readiness alerts ([details](../processor/graph-ingest/README.md#when-an-input-cannot-be-applied)) |
| alpha.22 | A configuration bucket with a key such as `nats.x` or `model_registry.x` | The key is ignored, with a warning. A start that writes a newer file does not even warn | Move the setting into the key `nats` or `model_registry`, and delete the old key |
| alpha.23 | A program that reads `nats.urls` from the configuration bucket | The URLs are no longer written there | Read them from the file |
| alpha.23 | A NATS URL that ever held a password or token | The credential stays in the bucket, also after you raise the file's `version` | [Purge it](../config/README.md#server-urls-stay-out-of-the-bucket) and change the credential |
| alpha.23, alpha.24 | A rule whose template fills a `publish` subject that is now [refused](#v010-alpha23) | The rule loads. The action fails when it runs, and nothing is sent | Watch `semengine_rule_action_failures_total{class="invalid"}` |
| alpha.23 | An `archival_streams` entry for `MAX_DELIVERY_EVENTS` | The configuration is refused. Once you remove the entry, the next start deletes notices beyond 7 days or 64 MiB | Copy out the notices you need first |
| alpha.24 | A `streams` entry without `subjects`, for a new stream of your own | The stream stores only its own name, and an input port on it receives nothing | List the subjects |
| alpha.24 | A stream whose `duplicates` was misspelled or `0s` | An earlier start may have cut the stream's window to 2 minutes, and it stays cut | Write the window you want |
| beta.1 | A rule pack that can write the graph, in a program or a test without graph-ingest. With `enable_graph_integration` on, most packs that only publish count too | The rule processor's `Start` asks for graph-ingest for 15 s by default, then warns and goes on. A caller that allows it less time gets an error | Start graph-ingest too, allow the time, or see [which packs wait](../processor/rule/docs/operations.md#which-packs-wait-for-graph-ingest) |

## Order of the rollout

Do steps 1 to 4 before you stop anything.

1. **Build.** Raise the `go` line in your `go.mod` to 1.27.5, and the Go version in your CI and build images. Then run
   `go get github.com/c360studio/semengine@v0.1.0-beta.1`, and fix what the compiler reports. Run `go vet` with your
   test build tags too: it finds the removed methods that only tests use.
2. **Check the configuration files without a server.** Load each one and run `composition.Validate`, or the `validate`
   verb of [`composition/cli`](../composition/cli). It reports nearly every refusal below, but only for the file: not for
   stored entries, rule files, TLS files or NATS permissions. Loading stops at its first group of errors, so repeat
   until it passes.
3. **Raise the file's `version`** when you corrected anything on a deployment that has started before. At an equal
   version the stored copy wins, and the old value still applies or stops the start. The file then replaces the stored
   settings, so first copy into it the changes made at run time that you want to keep.
4. **Prepare what is outside the program:** NATS permissions, clients, health probes, dashboards.
5. **Stop every copy of the old program.** This is required if you move stored rules or purge a stored URL.
6. **Correct the configuration bucket:** stored rules, a stored URL with a credential, and stored entries that the file
   does not have. Up to v0.1.0-beta.3 a higher `version` does not replace those. The first start can pass and the second
   one fail, so list the keys now (`nats kv ls semengine_config_<org>_<stem>`), or start twice before you call the
   upgrade done. Later releases remove the stored services, components and model registry among them.
7. **Start.** If parts of the graph run as separate processes, upgrade graph-query before graph-index; otherwise every
   `relationships` request fails until graph-query follows. With `security.tls.server` set, switch the health probes and
   the API clients to `https` in the same rollout.

To go back, stop every copy again. What you do with stored rules depends on the release you go back to:

- **alpha.21 or later:** leave them as they are. These releases use the same keys and refuse to start with an old one.
- **alpha.20 or earlier:** [move back](../processor/rule/MIGRATION.md#v010-alpha21-stored-rules-are-keyed-by-pack) the
  rules of the one pack that the old program reloads. Otherwise it runs only the file or inline rules, without a message.

## By tag

`v0.1.0-alpha.20` changed only documents. Unless a row says otherwise, a refused configuration stops the start, and the
error names the key or the stream.

### v0.1.0-alpha.17

| Who | What to change | Otherwise |
| --- | --- | --- |
| A program that builds its own service registry instead of calling `service.RegisterAll` | Register `service.NewMaxDeliveryObserverService` as `max-delivery-observer`, or set `"max-delivery-observer": {"enabled": false}` under `services` | The start fails and names the missing constructor |
| A program with no NATS client, or without the `MAX_DELIVERY_EVENTS` stream | Turn the service off in the same way | The start fails |
| A NATS user limited to listed subjects | Grant the [observer's subjects](../internal/maxdelivery/README.md#nats-permissions), or turn it off | The start times out; the client's log names the refused subject |

The new service logs and counts each message that JetStream gave up on, so an error-level line about a parked message can
be news about an old problem.

### v0.1.0-alpha.17.1

| Who | What to change | Otherwise |
| --- | --- | --- |
| Go code with a struct literal without field names of `service.Dependencies` or `service.ManagerConfig`; from alpha.21 also `config.Config`, from alpha.24 graph-gateway's `Config` | Name the fields: each has a new one | It does not compile |
| Anyone who ran an earlier version with a credential in a NATS URL | Treat stored logs as containing it | Earlier versions logged the URL as written |

### v0.1.0-alpha.18

| Who | What to change | Otherwise |
| --- | --- | --- |
| A product that registers a predicate or an entity type twice with different details, or one that SemEngine registers too | Keep one text and one set of details ([vocabulary/MIGRATION.md](../vocabulary/MIGRATION.md)) | The program panics, often before `main` runs; `RegisterPack` returns an error |
| Callers of the graph-index and graph-ingest request verbs | Send only the keys the verb defines, and `min_revision` as a whole number of zero or more | The request is refused as `invalid_request` |
| A configuration with two graph-lexical instances | Keep one, and [raise `version`](#order-of-the-rollout) | The start and the offline check refuse the second |
| A graph-ingest or objectstore JetStream input with `ack_policy` `all` or `none` | Replace the durable consumer, in [this order](../processor/graph-ingest/README.md#upgrading-from-ack_policy-all-or-none); it can lose or repeat messages if you skip a step. Raise `version` with the correction | The start is refused; with only the file corrected, it fails with `ack policy can not be updated` |
| A check that compares the warnings at start with a list | Record the list again: most `orphaned_port` warnings for buckets are gone, `missing_responder` is new | The check fails |

`missing_responder` says that graph-query has `embedding_enabled`, `spatial_enabled` or `temporal_enabled` on and the
component that answers is not in the configuration. Ignore it when that component runs in another process.

### v0.1.0-alpha.19

| Who | What to change | Otherwise |
| --- | --- | --- |
| Go code that uses a removed symbol (next table) | Use the replacement | It does not compile |
| Callers of `model.Watch` | Read the error it now returns | A stopped watch goes unnoticed; a linter may complain |
| A JetStream port with `deliver_policy: by_start_time` | Use `all`, `last`, `last_per_subject` or `new`, and [raise `version`](#order-of-the-rollout) | The configuration is refused. No component could start with it before |
| Go code that sets `DeliverPolicy` or `AckPolicy` in `natsclient.StreamConsumerConfig` | Correct a misspelled name | Setup returns an error. The default was used before, so a misspelled `new` read the whole stream |
| A component `config` with a key in another letter case, such as `Bucket_Name` | Write the key as the error shows it, and [raise `version`](#order-of-the-rollout) | The configuration is refused |

| Removed | Use instead |
| --- | --- |
| `natsclient.(*Client).CreateStream` | `EnsureStream`, which also accepts a stream that exists |
| graph-ingest's `(*Component).CreateEntity` | `pkg/projection.MutationClient.Create`, which adds no hierarchy, or send the entity on the stream, which does when `enable_hierarchy` is set |
| `ListCapabilities` on `model.Registry` and `model.RegistryReader`; `model.HealthAwareRegistry`, `model.ComposeHealth` | none |
| `graph/readiness`: `Watcher`, `NewWatcher`, `BucketSource` | watch the component's key in the `GRAPH_STATUS` bucket |
| `graph.Provider`, `message.BinaryStorable`, `message.BinaryContent`, `types.Keyable` | none |

### v0.1.0-alpha.21

| Who | What to change | Otherwise |
| --- | --- | --- |
| A configuration with a key SemEngine does not declare, `_comment` and `$schema` included, at the top level or inside `platform`, `nats`, `streams`, `archival_streams`, `components`, `security` or `model_registry` | Correct or delete it. Your product's own data goes under the top-level key `product`. In a `components` or `model_registry` entry, raise `version` too | Loading fails and names every such key. A stored entry with one stops the start |
| A stream or port with `retention: work_queue`, or another unknown `retention` or `storage` | Write `workqueue`. In `streams` an unknown value silently became `limits` or `file`: look at the live stream, and write the value it has. For a port, raise `version` | The configuration is refused. A value that differs from the live stream is refused at the start |
| Go code that passes `work_queue` in `natsclient.StreamAutoCreateConfig` | Write `workqueue` | Setup returns an error |
| A program that builds a `rule.ConfigManager` | Pass the pack ID: `rule.NewConfigManager("<pack_id>", logger)`. Then [move the stored rules](../processor/rule/MIGRATION.md#v010-alpha21-stored-rules-are-keyed-by-pack) from `rules.<id>` to `rules.<pack_id>.<id>` | It does not compile; then the start fails and lists the old keys |
| Callers of `component.SafeUnmarshal` or `component.Validatable` | Call `component.DecodeConfig`, set your defaults, then call your own `Validate`. Code that decodes outside the component registry calls `component.ValidateFactoryConfig` first and returns its error; `SafeUnmarshal` made that check itself | It does not compile. Without `ValidateFactoryConfig` it compiles, and unsafe input, such as a null byte in a string, is accepted |
| Callers of `natsclient.WaitForBucket` | Pass a timeout above zero, and long enough: it is now the time the wait may take, not a number of lookups | Zero or less is refused; a slow start can time out sooner |
| Callers of `natsclient.ValidateHeartbeatDeliveryPolicy` | Use `AckPolicy` `explicit` or leave it empty, and replace a durable consumer created with another value, as for alpha.18 | It returns an error. Code that settles with `SettleDelivery` or `SettleDeliveryWithRetry` is not checked and has to refuse `all` and `none` itself |

#### Metrics

Labels, types and meanings are the same. No release has both names.

| Old name | New name |
| --- | --- |
| `semengine_datamanager_entities_updated_total` | `semengine_graph_ingest_entities_updated_total` |
| `dispatch_queue_wait_seconds` | `semengine_dispatch_queue_wait_seconds` |
| `dispatch_processing_duration_seconds` | `semengine_dispatch_processing_duration_seconds` |
| `dispatch_queue_depth` | `semengine_dispatch_queue_depth` |
| `dispatch_inflight` | `semengine_dispatch_inflight` |
| `dispatch_submitted_total` | `semengine_dispatch_submitted_total` |
| `dispatch_completed_total` | `semengine_dispatch_completed_total` |

### v0.1.0-alpha.22

| Who | What to change | Otherwise |
| --- | --- | --- |
| A JetStream port that sets `retention`, `storage`, `replicas`, `retention_days` or `max_size_gb` to another value than the stream's declaration (its `streams` entry, or SemEngine's own), or where the declaration leaves it out | Remove the field from the port to keep what runs today; it was ignored. Or write the same value in the `streams` entry ([Streams](../config/README.md#streams)). If you change the port, raise `version` | The configuration is refused |
| A stream with a `max_age` that is not a duration, or above `106751d` | Correct it | The configuration is refused. The error no longer matches `config.ErrStreamBoundsUndeclared` |
| A stored `services.<name>` with a key in another letter case, such as `Enabled` | Write the key as the error shows it | The start fails |

### v0.1.0-alpha.23

| Who | What to change | Otherwise |
| --- | --- | --- |
| A rule that publishes to a subject that starts with `$`, is in `graph.mutation.>`, or has an empty part | Use `update_kv` for your own bucket and the triple actions for the graph ([details](../processor/rule/MIGRATION.md#v010-alpha23-a-rule-may-not-publish-into-a-storage-bucket)) | The rule does not load, and a stored one stops the start |
| A component with an output port on a subject that starts with `$` | Write your bucket through the key-value client and declare a `kv-write` port; change the graph with `pkg/projection.MutationClient`. Raise `version` | The configuration is refused |
| A JetStream output port that can publish a subject its stream does not store, or an input port with a subject that matches nothing the stream stores | Correct the port, and raise `version`. An input port may be wider than its stream. Widen the stream's `subjects` only if it should store more messages ([Streams](../config/README.md#streams)) | The configuration is refused |
| An `archival_streams` entry for `MAX_DELIVERY_EVENTS` | Remove it, after you copied out what you need | The configuration is refused |
| A stream with a negative `replicas`, or `duplicates` that is not a duration | Remove the value to keep what the stream has | The configuration is refused |
| Clients of the message logger's key-value routes | Read the configuration from the file, or from the bucket itself | The configuration bucket answers HTTP 403 |

After the upgrade, a warning about stored server URLs appears at each start until you raise the file's `version` or
purge the key. Earlier versions always stored them, so it does not mean that yours held a credential.

### v0.1.0-alpha.24

| Who | What to change | Otherwise |
| --- | --- | --- |
| A configuration with `security.tls.server` enabled, also when only for metrics or the websocket output | Give every client of the main HTTP port `https://`, the CA, and a client certificate where you require one. Check that the certificate covers the host names they use | The API no longer answers `http`: a `GET` gets HTTP 400 |
| The same, with health probes on the main port | Change the scheme to HTTPS, or probe the health listener, in the same rollout ([probes by deployment](../service/README.md#tls)) | The liveness probe fails, and Kubernetes restarts a healthy process again and again |
| The same, with files that cannot be applied, such as a key of another certificate | Correct them; until now only metrics and the websocket output read them | The start fails |
| Clients of graph-gateway | Keep a request body within 1 MiB, a query within 250 tokens and an answer within 16 MiB. `max_request_bytes` and `max_response_bytes` change the first and the last; if you set one, raise the file's `version` ([details](../gateway/graph-gateway/MIGRATION.md#answers-that-change-without-an-error)) | HTTP 413 for the body, HTTP 400 for the others |
| Clients that compare the text of a graph-gateway answer | Read fields by name; they now come in the order of the query | The comparison fails |
| A product that commits the generated component schemas | Generate them again: graph-gateway has the two new keys above | A test that compares them fails |
| A rule that publishes to `rule-deadline.>` | Use a subject of your own ([details](../processor/rule/MIGRATION.md#v010-alpha24-a-rule-may-not-publish-on-a-deadlines-subject)) | The rule does not load, and a stored one stops the start |
| Streams with malformed, repeated or overlapping subjects, within one stream or between two, SemEngine's own included | List each subject once. When one covers another, keep only the wider one; when neither does, such as `work.*.x` and `work.a.*`, see [Streams](../config/README.md#streams) | The configuration is refused |
| A `streams` entry without `subjects` that relied on resetting an existing stream to its own name | Write `"subjects": ["<name>"]` | The stream keeps the subjects it has |

### v0.1.0-beta.1

| Who | What to change | Otherwise |
| --- | --- | --- |
| Every program that imports SemEngine | Go 1.27.5 or newer in `go.mod`, CI and build images | The build fails, or `go` downloads the newer toolchain where that is allowed |
| Clients of graph-gateway that send a number for a `String` argument, or `null` for a required one | Send a string: `"85"`, not `85`. Do not send `null` for a required one, also when its variable has a default: leave the variable out ([details](../gateway/graph-gateway/MIGRATION.md#answers-that-change-without-an-error)) | HTTP 400. Until now a `value` of `85` was dropped and the answer listed every entity with the predicate |
| Code and tests that match the text of a JSON error | Match on something else; Go 1.27 words them differently | The match fails |

**When you upgrade the NATS server to v2.15.4,** whichever SemEngine version you run: a user who may subscribe to `x.*`
can no longer subscribe to `x.>`. Look for users with a `*` permission whose program subscribes with `>`, and grant `x.>`
if they need it. SemEngine is tested with v2.15.4 and does not require it.

**What survives a power cut** on the NATS host is now stated, with the server setting that decides it:
[When the NATS host loses power](power-loss.md). Nothing in SemEngine changed.
