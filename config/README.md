# config

Package `config` reads a SemEngine process's configuration: one JSON document, laid over built-in defaults, with a
few environment variables on top. It also declares the JetStream streams that configuration needs and creates them on
a NATS server, and its `Manager` keeps the configuration in a NATS key-value bucket so it outlives the process.

What it does not do: it does not connect to NATS (the caller hands `StreamsManager` and `Manager` a connected client),
and it does not write configuration back to a file. A change the `Manager` sees in its bucket while it runs updates
what `GetConfig` and `WatchModelRegistry` report; the `Manager` itself never starts, stops or rewires a component.

## Loading a configuration

```go
cfg, err := config.NewLoader().LoadFile("config.json")
if err != nil {
    return err // the file could not be read, or the document was refused
}
if err := cfg.Validate(); err != nil {
    return err // the document loaded but breaks a rule, such as a missing platform.id
}
```

`LoadFromBytes(data)` does the same for a document already in memory, for example after the caller has expanded
`${VAR}` references in it. Both loaders run the same steps, in this order:

1. Read the document and refuse it if it breaks a size, depth or key rule (below).
2. Lay it over the defaults. A key the document sets replaces the default; a key it leaves out keeps the default.
   Objects merge key by key, so `{"platform":{"id":"p1"}}` keeps the default `platform.region`. A value written in
   the document, including `false`, `0` or an empty list, replaces the default.
3. Apply the environment overrides.
4. Check that `platform.org` and `platform.id` together leave room for the entity IDs this deployment will create
   (ADR-104).

Write every key exactly as this README shows it. A key that differs from a key `Config` declares only in letter case
fails the load, naming the right spelling: `"nats":{"URLs":[...]}` fails with an error ending
`config key nats.URLs must be written nats.urls`. Names you choose (component, service, stream, archival
and model registry names) are yours to spell, and a component's or service's `config` payload belongs to that
component or service: loading does not check its keys.

Loading does not call `Validate`. The caller calls it, as in the example.

`Validate` also checks the host: that each configured TLS certificate, key and CA file exists, and it prints a
warning on standard error when `insecure_skip_verify` is set. `ValidateDocument` runs every other check and reads no
file and writes nothing, so a configuration reviewed on another machine (as `composition.Validate` does) gets the same
answer. Both check component entries in name order, so the first error for a document is the same on every run.

Neither reads what the certificate and key files hold, nor `client_ca_files`, `mode`, `acme` or an `mtls` block whose
TLS is off. The main HTTP listener, the metrics server and the websocket output apply `security.tls.server`, and a
block they cannot apply fails the start ([service/README.md](../service/README.md#tls)).

The defaults are: `platform.region` `gulf_mexico`, `nats.urls` `["nats://localhost:4222"]`, `nats.jetstream.enabled`
`true`, and one service, `heartbeat` (enabled, every 30 seconds).

### An example document

This document loads and validates as written:

```json
{
  "version": "1.0.0",
  "platform": {
    "org": "c360",
    "id": "vessel-001",
    "type": "vessel",
    "region": "gulf_mexico",
    "capabilities": ["radar", "ctd"],
    "environment": "prod"
  },
  "nats": {
    "urls": ["nats://nats-1.example.internal:4222", "nats://nats-2.example.internal:4222"],
    "jetstream": {
      "enabled": true,
      "max_memory": 1073741824,
      "max_file_store": 10737418240
    }
  },
  "services": {
    "metrics": {
      "enabled": true,
      "config": {"port": 9090, "path": "/metrics"}
    }
  },
  "components": {
    "udp-mavlink": {
      "type": "input",
      "name": "udp",
      "enabled": true,
      "config": {"port": 14550, "subject": "input.udp.mavlink"}
    }
  },
  "streams": {
    "SENSOR": {
      "subjects": ["sensor.>"],
      "max_age": "7d",
      "max_bytes": 1073741824,
      "discard": "old"
    }
  }
}
```

The sections:

- `platform`: who this deployment is. `org` and `id` are required by `Validate`; they are the first two parts of
  every entity ID the deployment creates (ADR-102). `environment` is a label for logs only and does not separate two
  deployments: give each deployment its own `id`. `platform.instance_id` was removed and is refused at load.
- `nats`: the server URLs, and whether JetStream is used. `max_memory` and `max_file_store` are what the operator
  expects the server's account limits to be; `StreamsManager.VerifyJetStreamLimits` logs a warning when the server's
  real limit is lower. They do not change the server's limits, which are set in the server's own configuration. The
  URLs can carry a credential, so the `Manager` never stores them (see "Server URLs stay out of the bucket").
- `services` and `components`: one entry per service or component instance, keyed by its name. Each `config` object
  is passed to that service or component unread. A component entry needs `type` (one of `input`, `processor`,
  `output`, `storage`, `gateway`) and `name` (the factory that builds it).
- `streams`: JetStream streams to create, keyed by stream name (see "Streams" below).
- `product`: the place for your product's own data, any JSON value: `"product": {"tier": "edge"}`. SemEngine carries it
  to your program as `Config.Product`, a `json.RawMessage`, and never reads it. `Config.Product` is empty when the key
  is absent or `null`, so check its length before you decode it. It counts toward the size and nesting limits below. It
  is not stored in the configuration bucket: the file supplies it on every boot.

### What loading refuses

Loading fails, and returns no `Config`, when:

- The document is not exactly one JSON object (a document that is `null` is refused too), is larger than 10 MB, or
  nests deeper than 100 levels.
- A value does not fit its field: for example `"urls": "nats://a:4222"` (a string where a list is expected), a
  fraction in `max_memory`, or an unknown key inside a `services` entry. The error carries the decoder's message.
- The document sets a NATS setting that nothing in SemEngine applies yet. These keys are refused when present,
  whatever their value and in any letter case: `nats.username`, `nats.password`, `nats.token`,
  `nats.max_reconnects`, `nats.reconnect_wait`, `nats.jetstream.domain`, `nats.jetstream.retention_policy` and
  `nats.jetstream.replication_factor`. Each comes back when the code that connects to NATS uses it.
- `SEMENGINE_NATS_USERNAME`, `SEMENGINE_NATS_PASSWORD` or `SEMENGINE_NATS_TOKEN` is set to a value that is not empty,
  for the same reason. To log in to NATS, see "Logging in to NATS and TLS" below.
- The document sets `nats.credentials_file`, `nats.nkey_seed_file`, `nats.token_file` or `nats.tls`, and the program
  loads it with `LoadFile` or `LoadFromBytes`. The two loads in that section accept them.
- The document sets `platform.instance_id`, in any letter case.
- A key differs from the key `Config` declares only in letter case, such as `"NATS"` or `"Enabled"` inside a
  `services` entry (above). When the document also sets one of the refused keys above, the error names that key
  instead.
- The document sets a key SemEngine does not declare at the top level, inside `platform`, `nats`, `security` or
  `model_registry` at any depth, or inside a `streams`, `archival_streams` or `components` entry, whatever its value,
  `null` included. That covers a misspelling, such as `stream` for `streams` or `enable` for `enabled` in
  `security.tls.server`, and keys other tools add, such as `$schema` or `_comment`. One error names every such key and
  the names declared beside it. Correct the name, delete the key, or, only for your product's own data, move it under
  `product`. A key refused by name or for its letter case (above) is reported first; a value that does not fit its
  field, and a refused environment variable, only after every such key is gone.

When one object repeats a key, only the last value counts: the earlier ones are dropped, their keys unchecked.

Loading does not check the keys inside a component's `config` or a model endpoint's `options`: they belong to the
component and to the model provider. A component's own constructor may still refuse one.

### Logging in to NATS and TLS

Your program connects to NATS, not this package. So a setting that says how to connect is accepted only by the two loads
that hand it back to you:

```go
cfg, natsOptions, err := config.NewLoader().LoadFileWithNATSOptions("config.json")
if err != nil {
    return err
}
client, err := natsclient.NewClient(strings.Join(cfg.NATS.URLs, ","),
    append(natsOptions, natsclient.WithLogger(logger))...)
```

`LoadFromBytesWithNATSOptions(data)` does the same for a document in memory. Both accept and refuse what `LoadFile` and
`LoadFromBytes` do, and accept these keys as well:

| Key | Value |
| --- | --- |
| `nats.credentials_file` | path of a credentials file (`.creds`) |
| `nats.nkey_seed_file` | path of a file that holds an NKey's seed |
| `nats.token_file` | path of a file that holds a token; white space around the token is ignored |
| `nats.tls` | the same block as `security.tls.client`; the connection must then use TLS |

```json
"nats": {
  "urls": ["nats://nats.example.com:4222"],
  "credentials_file": "/etc/app/user.creds",
  "tls": {
    "ca_files": ["/etc/app/ca.pem"],
    "mtls": {"enabled": true, "cert_file": "/etc/app/client.pem", "key_file": "/etc/app/client.key"}
  }
}
```

- **The file names where a secret is, never the secret.** `nats.username`, `nats.password` and `nats.token` stay refused.
  A user name and password go inside a server URL.
- **One way to log in.** `NewClient` refuses two of the three file keys, and one of them with a login in any server URL,
  `SEMENGINE_NATS_URLS` included. TLS goes with each of them.
- **TLS always checks the server.** `"tls": {}` trusts the machine's own CAs, and `ca_files` adds to them.
  `insecure_skip_verify: true` is refused. The client certificate under `mtls` is used only with `enabled: true`.
- **An empty value is refused**, `null` included, anywhere inside these keys, and so is `mtls.enabled: true` without
  both files. A template that filled in nothing then does not turn a login off, and `validate` reports it.
- **Loading opens none of these files.** `NewClient` does, and its error names the key and the path.
- **The settings are not in the `Config`**, in `GetConfig` or in the configuration bucket. A `nats` value in the bucket
  that sets one is refused.

### Which files LoadFile reads

The path must end in `.json` or `.json5`; either way the content is read as plain JSON. A relative path must stay
inside the current working directory once `.` and `..` are resolved, so `../config.json` is refused. An absolute path
may point anywhere, but is refused if a file or directory name in it contains `..`. Symbolic links are followed: a
link to a regular file is read, wherever the file is. A directory or a device is refused.

### Environment overrides

These variables, when set and not empty, replace the document's value:

| Variable | Replaces |
| --- | --- |
| `SEMENGINE_PLATFORM_ID` | `platform.id` |
| `SEMENGINE_PLATFORM_TYPE` | `platform.type` |
| `SEMENGINE_PLATFORM_REGION` | `platform.region` |
| `SEMENGINE_NATS_URLS` | `nats.urls`, split at commas; spaces are not trimmed, so write `a,b`, not `a, b` |

An empty variable is the same as an unset one, so an override cannot set a value to empty.

## Sharing a configuration between goroutines

`NewSafeConfig(cfg)` wraps a `Config` for concurrent use. `Get` returns a deep copy, so a caller can change it without
affecting anyone else. `Update` validates a new `Config` and swaps it in. To change part of the configuration, use
`Mutate`, which holds the lock from the read to the swap:

```go
err := safe.Mutate(func(cfg *config.Config) error {
    c := cfg.Components["udp-mavlink"]
    c.Enabled = false
    cfg.Components["udp-mavlink"] = c
    return nil
})
```

`Get`, then a change, then `Update` can lose a change another goroutine made between the two calls. The function
passed to `Mutate` must not call `Get`, `Update` or `Mutate` itself: it would wait forever on the lock it is running
under.

## The configuration manager

`Manager` stores a deployment's configuration in a NATS key-value bucket, the configuration bucket, so that it survives
a restart and another process (an operator's tool, a UI) can change what the next boot runs. The bucket is named
`semengine_config_<org>_<stem>` from the document's `platform.org` and the `platform.id` it declares:
`config.BucketName("acme", "dep")` returns `semengine_config_acme_dep`.

The rest of a boot, in order, is in [Booting SemEngine from your own main](../docs/boot.md).

```go
func run(ctx context.Context, cfg *config.Config, client *natsclient.Client, logger *slog.Logger) (err error) {
    mgr, err := config.NewConfigManager(cfg, client, logger)
    if err != nil {
        return err
    }
    // Installed before Start: a failed Start whose rollback also fails leaves its cleanup for Stop.
    defer func() {
        // ctx may have ended by now; Stop needs a context that has not.
        stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
        defer cancel()
        err = errors.Join(err, mgr.Stop(stopCtx))
    }()
    if err := mgr.Start(ctx); err != nil {
        return err
    }

    platformID := mgr.GetConfig().Get().Platform.ID // the effective identifier, such as "dep-800dff"
    logger.Info("configuration ready", "platform_id", platformID)
    <-ctx.Done()
    return nil
}
```

### Start and Stop

`Start(ctx)` does all of its work under `ctx`: it acquires the bucket, establishes the platform identity (below),
decides whether the file or the bucket wins, and opens the watches. It refuses a `nil` or ended `ctx`, and refuses
every call after the first with `errs.ErrAlreadyStarted`, including a call after `Stop`: build a new `Manager` to start
again. Once `Start` has returned, ending its `ctx` stops nothing; the watches run until `Stop` (ADR-113).

`Stop(ctx)` closes every channel the `Manager` handed out, stops every watch and waits for the `Manager`'s goroutines.
It refuses a `nil` `ctx`. On any non-nil `ctx` (live or already ended) it initiates teardown at once and uses `ctx`
only to bound the wait for goroutines to exit, returning `nil` once all are joined or `ctx`'s error if `ctx` ended
first so a later `Stop` can finish waiting. Pass a fresh bounded context on shutdown so watches have time to drain.

`Started()` reports whether a `Start` has succeeded: false before `Start` and after a `Start` that refused, true from a
successful `Start` on, including after `Stop`. It is not a health check. Until it is true, `GetConfig` holds the
declared `platform.id`, and the component manager refuses a platform built from it.

### Platform identity

The first `Start` on an empty bucket mints the deployment's effective `platform.id`, the declared value plus a
six-character hexadecimal suffix such as `dep-800dff`, and records it in the bucket's `platform_identity` key. Every
later `Start`, in this process or another with the same document, adopts the recorded value. `Start` refuses a bucket
whose record names another `platform.org` or another declared `platform.id`, and a bucket that holds configuration but
no record (ADR-104).

### Which copy wins

| At `Start` | Result |
| --- | --- |
| The bucket holds no configuration (first boot) | The file is written to the bucket |
| The file's `version` is newer than the bucket's | The file is written to the bucket, and stored entries it does not have are removed |
| The versions are equal, or the file's is older | The bucket wins |
| Either version is not a semantic version, including a file with no `version` | The bucket wins |

Versions are compared with `CompareVersions`. A version is three whole numbers, such as `1.10.0`, each with no sign and
no leading zero; a `v` in front is allowed. Write a date as `2026.1.5`: `2026.01.05` is not a semantic version, so the
bucket wins and the file's edits are not applied. `Start` then logs the warning `Failed to compare versions`, which
gives both versions and what is wrong. When the malformed one is in the bucket, raising the file's `version` does not
help: store a correct one there, for example with
`nats kv put semengine_config_<org>_<stem> version '"2026.1.5"'`.

The bucket's `version` is stored as a JSON string. A bucket with no
`version` key compares as `0.0.0`, and so does a stored value that fails to decode into a string, such as a number (with
a warning in the log), so a file at `1.0.0` wins over either. A stored JSON string that is not a semantic version, such
as `"latest"`, cannot be compared, and the bucket wins. A stored `null` decodes as an empty string, which is not a
semantic version either, so the bucket wins. When the bucket wins, its `services` and `components` entries replace the
file's, so a component deleted at run time stays deleted at the next boot; to bring the file's set back, raise the
file's `version`. A stored `model_registry` replaces the file's; a stored `nats` is decoded over the file's `nats`
section, so a key it leaves out keeps the file's value, and its `urls` are ignored. The stored `platform` key is a copy
for readers and is never applied. `nats` and `model_registry` are one key each: `Start` ignores a key such as `nats.x`
or `model_registry.x` and logs a warning naming it. When the file is written, `version` is written last, so a write cut
short leaves the bucket's old `version`, or none. The next boot writes the file again only when the file's `version` is
newer than that. A file with no `version`, or `0.0.0`, is not newer than a missing one, so the next boot selects the
partly written bucket instead; raise the file's `version` to write it again.

When it writes a newer file, `Start` also removes every stored `services.<name>`, `components.<name>` and
`model_registry` the file does not have, whoever stored it. It does so after its other writes and before `version`, and
first logs one warning that names the keys, the bucket and both versions, and no value. All other keys stay, such as
those of a key family.

**Copy the stored entries you want to keep into the file before you raise its `version`**, for example a component a
program added with `PutComponentToKV`. Do the same before the first start with a release that removes entries, when you
upgrade from v0.1.0-beta.3 or earlier. A file that already compares newer removes them on that start, also when the
stored `version` is missing or does not decode and so counts as `0.0.0`.

A removed value stays in the key's history, which keeps up to four earlier values, until later writes to the key push
it out. To read it, find its revision with `nats kv history semengine_config_<org>_<stem> components.<name>`, which
shortens the values, then run `nats kv get semengine_config_<org>_<stem> components.<name> --revision <n> --raw`. Put it
in the file and raise `version` again. To erase a removed value that holds a secret, run `nats kv purge` on its key.

### Server URLs stay out of the bucket

A server URL can carry a credential, such as `nats://user:password@host:4222`, and other programs read the bucket. So
the `Manager` writes the `nats` section without its `urls`, and `GetConfig` always returns the URLs of the file, or of
`SEMENGINE_NATS_URLS`. When a `nats` value it reads, at `Start` or while it runs, has `urls`, it ignores them, applies
the other settings, and logs a warning that names the key and prints no URL.

A bucket written by v0.1.0-alpha.22 or earlier holds the URLs, and any credential in them. To remove it:

1. Stop every program that uses the bucket.
2. Run `nats kv purge semengine_config_<org>_<stem> nats` and answer yes. This also removes the stored JetStream
   settings, so the file's apply.
3. Change the credential on the server and in the file, and start the program.

Raising the file's `version` is not enough. It replaces the value, which ends the warning, but the bucket keeps up to
four earlier values of each key, and the credential stays in those until the purge.

### Names

Each service and component name is stored as the key `services.<name>` or `components.<name>`, with every space
written as `_`. The name must then be one key token: no `.`, `*` or `>`. `Start` refuses such a name, and two names
that map to the same key (`a b` and `a_b`), before it touches the bucket. A name with a space appears under its key's
name from `Start` on: a file component `a b` is `a_b` in `GetConfig`.

### When Start fails

`Start` returns an error naming the key, and leaves every writer refusing, when:

- a name or a value cannot be written (found before the bucket is touched, so nothing is written, not even the
  identity record);
- the bucket cannot be listed or read;
- a stored `services`, `components`, `nats` or `model_registry` entry does not decode, or the configuration with the
  stored entries applied is not valid (that error names the setting);
- the value stored under `nats`, `model_registry`, `services.<name>` or `components.<name>` sets a key loading refuses
  in that section of a document (see "What loading refuses");
- writing the file to the bucket fails, or removing an entry the file does not have. If that happened before `version`
  was written, the bucket keeps its old one, and the next boot with the same newer file does both again;
- any watch does not open.

To repair a stored entry `Start` cannot apply, correct the stored value. If both versions are semantic versions, you can
instead set the file's `version` higher than the bucket's. That replaces the other stored settings with the file's too,
and removes every stored service, component or model registry the file does not have, the refused one included.

Before it returns, a failed `Start` rolls back what it acquired, such as a watch it opened, with a budget of five
seconds of its own. When the rollback succeeds the `Manager` holds nothing. When it fails, its error is joined into
`Start`'s error and the rest of the cleanup is kept for `Stop`, which is why the example above installs its bounded
`Stop` before calling `Start`.

A change written to the bucket while the `Manager` runs that does not decode, or a `nats`, `model_registry`,
`services.<name>` or `components.<name>` value that sets a key loading refuses or makes the configuration not valid, is
logged as an error and none of it is applied. The process keeps running on its earlier values, but the refused value
stays in the bucket and stops the next `Start`. Correct it before you restart; the logged error names the key.

### Next-boot writes

`PutComponentToKV(ctx, name, cfg)` and `DeleteComponentFromKV(ctx, name)` write or delete `components.<name>` and
update `GetConfig` before they return; a put whose key the watcher has already applied at a newer revision keeps that
newer value, and a delete never erases a later put of its key: no watcher event is applied between the delete reaching
the bucket and its removal from `GetConfig`. They record what the next boot runs: they never start, stop or restart a
component in the running process. `WatchModelRegistry()` returns a channel that receives the model registry each time
its key changes, and closes when `Stop` runs.

A component stored this way stays in the configuration later boots use, enabled or disabled as it was stored, until it is
replaced or deleted, or until a newer file without it is written (see "Which copy wins").

`PutComponentToKV` checks the whole configuration with the new component in it before it writes, as the next `Start`
does. When the check fails, the error says `refused, nothing stored`, and the bucket and `GetConfig` keep what they had.
The fault can also lie outside the component:

- It conflicts with another component. To exchange something only one of two components may have, such as a stream
  subject, delete one, put the other, then put the first back.
- The configuration has a fault elsewhere, such as a TLS file that is missing. Repair that, then put the component again.

Component writes and bucket changes on one `Manager` wait for each other while this runs. Two `Manager`s on one bucket,
or a program that writes to the bucket directly, can still store components that conflict, and the next `Start` fails.

### Key families

A key family gives another owner its own keys, `<prefix>.<name>`, in the same bucket. The prefix is one token or several,
such as `rules.semteams`; the name is one token. A prefix has at most 511 bytes and 63 tokens, which leaves room for the
longest name (512 bytes) in a key; `NewKeyFamily` refuses a longer prefix:

```go
rules, err := config.NewKeyFamily("rules.semteams", func(e config.KeyFamilyEntry) {
    logger.Info("rule changed", "name", e.Name, "deleted", e.Operation == config.KeyFamilyDelete, "initial", e.Initial)
})
if err != nil {
    return err
}
mgr, err := config.NewConfigManager(cfg, client, logger, config.WithKeyFamily(rules))
```

After `Start`, the handler receives every entry present when the watch opened (`Initial` is true), then each put and
delete. It runs on the `Manager`'s goroutine and must not block: `Stop` waits for it. `Name` is not checked: a key some
other program wrote to the bucket can hold a name that the family's own calls refuse, such as one over 512 bytes, and
the handler receives it. The family's `Get`, `Put`,
`Create`, `Delete` and `Names` reach only `rules.semteams.*` keys, and return an error until `Start` has succeeded. The
`Manager` never decodes a family's values. `NewConfigManager` refuses a prefix whose first token the `Manager` uses
itself (`services`, `components`, `platform`, `nats`, `model_registry`, `platform_identity`).

Families with different prefixes do not overlap: `rules.a`, `rules.b` and `rules` each receive only their own members,
and a write to one does not disturb another's initial set. Register each prefix once: `NewConfigManager` does not refuse
a second family with the same prefix, and both would receive every entry. `ParentNames(ctx)` lists the names of the
current keys one token below the prefix's parent, sorted. For `rules.semteams` those are the keys `rules.<name>`, which
belong to no pack. It refuses a prefix of one token, which has no parent.

#### Waiting for the complete initial set

The `Initial` entries are not proof that the handler has the whole family: a write to the family made while they are
being delivered can be missing from them. `family.WaitInitial(ctx)` is the complete check. It returns nil once every
initial entry, deletes included, has reached the handler and no write to the family ran in between, so the handler's
state is the family's state at one point in time, and later entries continue from it in order. It returns an error
when:

- a write to the family ran while the process started. The message names two numbers, the family's last stream
  sequence before the watch opened and the one after its initial entries; they differ. Nothing is wrong with the
  stored data: restart the process, which takes a fresh snapshot. A program that writes to the family while starting
  can see this on a share of its boots;
- the watch ended before the initial entries were complete, the second sequence read failed, or the `Manager` was
  stopped first;
- `ctx` ended first (the wait is bounded by the caller's context, and a nil `ctx` is refused).

An empty family completes with nil. The answer is settled once and is the same for every caller. `Start` itself fails
if the first sequence cannot be read. Call `WaitInitial` after `Start` has been called (a family that was never
registered, or a `Manager` never started, leaves it waiting until `ctx` ends).

```go
if err := rules.WaitInitial(ctx); err != nil {
    return err // do not act on the entries received so far
}
```

How far to trust it: the two sequence reads show that no write landed between them, and on this bucket nothing else
removes a message (it has no age or time-to-live limit; old revisions are pruned only when a write adds a newer one).
Messages removed from the bucket's stream outside the key-value API, with `nats stream purge` or `nats stream rmm`,
can change the family without a new sequence, so `WaitInitial` cannot see them. That is an operator act and is not
covered. The check was measured against nats.go v1.55.0 and the NATS server image the test fixture pins, in 50 of 50
snapshots of a stable family of 769 members, on an empty family, and under a continuous writer, where every snapshot
it declared complete equalled the acknowledged writes; about half the snapshots under that writer failed instead. How
nats.go or nats-server behave at other versions is not promised; a bump of either reruns the measurement.

## Streams

`NewStreamsManager(client, logger).EnsureStreams(ctx, cfg)` creates the JetStream streams the configuration needs. For
a stream that already exists, it compares the stream's settings with the declaration and updates the ones that
differ. The streams come from three places: the framework's own
streams, the `streams` section, and the JetStream output ports of the configured components. One declaration decides
each stream: its `streams` entry, else the framework's own, else the first output port by component name.

An entry's `subjects` are what the stream stores, and replace the ones it has. An entry may leave them out, for example
to change only the bounds. For one of SemEngine's own streams, `LOGS`, `HEALTH`, `METRICS`, `FLOWS` and
`GOVERNANCE_VERDICT_AUDIT`, the stream then keeps SemEngine's subjects, such as `logs.>`. An entry that does list
subjects for one of them must repeat SemEngine's, or what SemEngine publishes there is no longer stored. For any other
stream, one that already exists keeps the subjects it has, or none when it copies another stream (a source or a mirror),
and a new one gets its own name as its only subject. To set an existing stream back to its name, list the name:
`"subjects": ["WORK"]`.

The server refuses some subject lists whatever streams it has. `Validate`, the offline check and `EnsureStreams` refuse
them too, before any stream is created or changed, with one error that lists every such subject:

- **A malformed subject:** an empty one, one with an empty part (`a..b`), one with `>` before the last part (`a.>.b`), or
  one with whitespace.
- **Two subjects in one list that can match the same message**, or one listed twice. When one covers the other, such as
  `work.>` and `work.a.>`, list only the wider one. When neither covers the other, such as `work.*.x` and `work.a.*`,
  list subjects that do not overlap and still cover the messages the stream must store, such as `work.*.*` alone.
- **Two streams whose subjects overlap.** Only one stream can store a subject, so narrow or remove it in one of the two.
  SemEngine's own streams count: `logs.>` in another entry is refused while `LOGS` keeps its own subjects, and so is `>`.

Some lists pass this check and can still fail at boot, because the answer depends on the streams on the server:

- A subject the server reserves for itself, such as `$JS.API.X`, is refused on a new stream. A stream that exists with
  acknowledgements turned off (`no_ack`) can store it.
- A new stream whose entry lists no subjects gets its name as its subject, which another stream may already store.
- A stream that this configuration does not declare can already store a subject.
- A subject that moves from one existing stream to another can still belong to the old one when the new one is updated.

A `*` or `>` inside a longer part, such as `a*`, passes `Validate` and `EnsureStreams` in an entry, because the server
reads it as plain text, not as a wildcard (read and tried at nats-server v2.15.4; later versions are not promised). The
offline check and the component manager at boot are stricter: they refuse it as `malformed_subject`, in an entry as on a
port. Only a program that provisions streams without the component manager can use such a subject.

Every stream must be bounded. Each needs a finite `max_age` (a Go duration such as `168h`, or a number of days such as
`7d`, at most `106751d`), a `max_bytes` above zero, and a `discard` policy: `old` drops the oldest messages when the
stream is full, and `new` refuses new ones. No default fills these in. A stream that must keep everything is declared
under `archival_streams` with an `owner` and a `reason`; it is the only exception to the finite bounds. Its entry needs
no `max_age`, and none is applied, but one that is written must still be a duration. To watch an archival stream's size,
turn on the storage observability service with `"storage-observability": {"enabled": true}` under `services` (see
"Enabling it" in `service/README.md`). `Validate` checks all of this without a server (`ValidateStreamDeclarations`),
and `EnsureStreams` checks it again before it creates anything, so a configuration with a missing bound creates no
streams at all.

The bounds of SemEngine's own `MAX_DELIVERY_EVENTS` stream are fixed: 7 days, 64 MiB and `discard: old`. `Validate` and
`EnsureStreams` refuse an entry that names it, in `archival_streams` as in `streams`. Remove such an entry. If an earlier
version accepted it in `archival_streams`, the next boot restores the fixed bounds, which deletes notices outside them.

A stream may also set `storage`, `file` (the default) or `memory`, and `retention`, `limits` (the default), `interest`
or `workqueue`. A JetStream port takes the same names, but may only repeat what the stream's declaration says (below).
Any other value, such as `work_queue` or `Memory`, is refused by `Validate` and `EnsureStreams` with an error that lists
each stream, field and value; it is never replaced by the default. The same error lists a `max_age` or
`duplicates` that is not a duration, such as `soon` or `106752d`, and a negative `replicas`, on every stream, archival
or not. It does not match `ErrStreamBoundsUndeclared`.
A `max_age` that is omitted, zero or negative on a stream that is not archival does, unless an earlier check refuses the
configuration first, such as the comparison with a port's `retention_days` (below). An omitted `storage` or `retention`
applies only when the stream is created, and is not compared with a stream that exists.
`replicas` is how many NATS servers keep a copy of the stream; left out or `0`, it means one.
`duplicates` is how long the server remembers a message ID, so that a repeated publish is dropped. Left out or
zero, such as `0s`, the NATS server chooses the window when it creates the stream: usually 2 minutes, but it can be
shorter under a short `max_age`. An existing stream keeps the window it has. Zero does not turn the check for repeated
messages off. To shorten the window of an existing stream, write the one you want, such as `2m`. SemEngine shortens a
window you set, or one an existing stream has, to the `max_age` applied to the stream when it is longer, and logs a
warning.

A JetStream port in a component's configuration, input or output, can also set policy for its stream. These fields
create nothing when another declaration decides the stream, so each one a port sets must have the same value there:

| Port field | Field in the `streams` entry | Compared as |
| --- | --- | --- |
| `retention` | `retention` | the name |
| `storage` | `storage` | the name |
| `replicas` | `replicas` | the number |
| `retention_days` | `max_age` | the duration: 2 days equals `48h` |
| `max_size_gb` | `max_bytes` | the bytes: 1 equals `1073741824` |

`Validate` and `EnsureStreams` refuse a declaration that has another value or leaves the field out, even when the port
names the default, with an error that lists every such port and field. Remove the conflicting field from the port to
keep the declared stream policy. To get what the port says instead, write its value in the `streams` entry. Change the
stream declaration only where operator overrides are allowed: `MAX_DELIVERY_EVENTS` refuses a `streams` entry. Archival
streams remain unlimited in age and size, whatever a port or an entry says. When the stream already exists, a new
`retention` or `storage` is refused at boot (next paragraph), a shorter `max_age` or smaller `max_bytes` is applied at
boot and can delete messages outside it (when the server does so is not promised), and `replicas` changes nothing. A
port whose stream this configuration does not declare, and a port that a component builds in Go, are not compared.

The same error lists a port whose `subjects` do not fit the subjects its stream's declaration lists, which for one of
SemEngine's own streams are SemEngine's when the entry leaves them out. When a declaration has none, ports are not
compared here, because it does not say what the stream stores: `EnsureStreams` checks its output ports (below).

- An **output** port is refused when it can publish a subject the stream does not store, because that publish fails, or
  is stored by another stream that lists the subject and still counts as a success. The stream's subjects are taken
  together: `a.>` is accepted when the stream lists `a.*` and `a.*.>`. A port declared more widely than its stream is
  refused even when its component publishes only subjects the stream stores: narrow the port.
- An **input** port is refused when one of its subjects matches nothing the stream stores, because it would never receive
  a message. A subject wider than the stream is accepted, and receives what the stream stores.

Correct the port's subject, or change the `subjects` of the stream's `streams` entry so that they cover it; on a stream
that exists the new list is applied at boot. Add the port's subject when it overlaps none in the list. When it is wider
than one, put it in that one's place: for a port on `work.>` and an entry with `work.a.>`, the entry becomes
`["work.>"]`, never both. When the two only cross, use subjects that cover both, as above. `MAX_DELIVERY_EVENTS`
refuses an entry. When two output ports share an archival stream without an entry, the first port decides; if its
subjects do not cover the second's, add an entry whose subjects cover both ports, following the same rule. A port
subject that is malformed, or that has a wildcard inside a longer part, such as `a*`, is not compared here; the
composition check refuses it.

When a stream's declaration has no subjects, only the server knows what it stores. `EnsureStreams` then compares each
configured output port with the subjects the stream has on the server, or with the stream's name when it is new, and
refuses every port they do not cover. It does this before it creates or changes any stream, and also stops there when it
cannot read the stream. A stream that only copies others stores no publish itself, so an output port on it is refused:
name the stream it copies. `Validate` and the offline check do not report such a port, and nothing reports an input port
that matches nothing on such a stream: it waits. List the subjects to have both checked without a server. A stream
edited on the server later is not checked again until the next boot.

`Validate` and `EnsureStreams` also refuse an enabled component whose `ports` block has an output port on a subject that
starts with `$`, such as `$KV.<bucket>.<key>`, before any stream is created. A port that a component declares only in Go
is refused when the component is declared or built, when the streams may already exist. `component/README.md` ("Ports")
says why and what to use instead.

When a refused stream already exists, look at it first (`nats stream info <STREAM>`). To keep it as it is, write the
value it has. A different value is refused at boot, as the next paragraph says. `nats stream edit` can change `limits` to
`interest` or back, and `interest` starts deleting acknowledged messages. The server refuses a change of storage, or to
or from `workqueue` (read at nats-server v2.15.4; later versions are not promised), so that means draining the stream and
creating it again, which deletes the messages still in it.

`EnsureStreams` also refuses to create a stream whose name belongs to a NATS key-value bucket or object store
(`ErrBackingStreamNotProvisionable`). It fails, changing nothing on that stream, when an existing stream's storage
type or retention policy differs from the declaration (`ErrStreamNonEditableDrift`): those two are not updated in
place.

## Comparing versions

`CompareVersions("1.2.0", "1.10.0")` compares two semantic version strings, such as `Config.Version`, and returns -1,
0 or 1. It returns an error when either is not three whole numbers with no sign and no leading zero.
