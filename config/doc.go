// Package config reads a SemEngine process's configuration and declares the
// JetStream streams it needs, and its Manager keeps that configuration in a
// NATS key-value bucket across restarts.
//
// # Loading
//
// A Loader reads one JSON document, lays it over built-in defaults, applies
// the environment overrides, and checks that platform.org and platform.id leave
// room for the entity IDs the deployment will create (ADR-104). It does not
// call Validate; the caller does:
//
//	cfg, err := config.NewLoader().LoadFile("config.json")
//	if err != nil {
//		return err
//	}
//	if err := cfg.Validate(); err != nil {
//		return err
//	}
//
// LoadFromBytes does the same for a document already in memory. A key the
// document sets replaces the default, including false, 0 or an empty list; a
// key it leaves out keeps the default; objects merge key by key.
//
// Write every key exactly as the README shows it. A key that differs from a
// declared key only in letter case fails the load, naming the right spelling.
// Names a deployment chooses (component, service, stream, archival and model
// registry names) are not checked, and a component's or service's config
// payload belongs to its owner, which decodes it.
//
// Loading fails, returning no Config, when the document:
//   - is not exactly one JSON object (null is refused too), is larger than
//     10 MB, or nests deeper than 100 levels;
//   - has a value that does not fit its field, such as a string where a list
//     is expected, or an unknown key inside a services entry (the error
//     carries the decoder's message);
//   - sets platform.instance_id, which was removed (ADR-102);
//   - sets a NATS setting nothing in SemEngine applies yet: nats.username,
//     nats.password, nats.token, nats.max_reconnects,
//     nats.reconnect_wait, nats.jetstream.domain,
//     nats.jetstream.retention_policy or nats.jetstream.replication_factor.
//     These are refused when present, whatever their value and in any letter
//     case, so a setting an operator wrote is never silently ignored;
//   - sets nats.credentials_file, nats.nkey_seed_file, nats.token_file or
//     nats.tls, unless the load is one that returns the options for them (see
//     "Logging in to NATS and TLS");
//   - has a key that differs from a declared key only in letter case, such as
//     "NATS" or nats "URLs": the error names the key as written and as
//     declared, for example "config key nats.URLs must be written nats.urls".
//     When the document also sets one of the keys above, that refusal wins;
//   - sets any other key not declared at the top level, inside platform, nats,
//     security or model_registry at any depth, or inside a streams,
//     archival_streams or components entry, null included. One error names every
//     such key and the names declared beside it.
//
// When one object repeats a key, only the last value counts: the earlier ones
// are dropped, their keys unchecked.
//
// Loading does not check the keys inside a component's config or a model
// endpoint's options: they belong to the component and to the model provider.
//
// A product's own data goes under the top-level key product: any JSON value
// within the document's size and nesting limits, returned as Config.Product,
// which SemEngine never reads. It is empty when the key is absent or null.
//
// # Logging in to NATS and TLS
//
// LoadFileWithNATSOptions and LoadFromBytesWithNATSOptions load a document as
// LoadFile and LoadFromBytes do, and also accept nats.credentials_file,
// nats.nkey_seed_file, nats.token_file and nats.tls. They return the natsclient
// options that apply those settings, which the caller passes to
// natsclient.NewClient; the Config does not hold them. LoadFile and
// LoadFromBytes refuse all four, so a program that would ignore them does not
// start.
//
// # Environment overrides
//
// When set and not empty, SEMENGINE_PLATFORM_ID, SEMENGINE_PLATFORM_TYPE,
// SEMENGINE_PLATFORM_REGION and SEMENGINE_NATS_URLS replace the document's
// platform.id, platform.type, platform.region and nats.urls. The URL list is
// split at commas and spaces are not trimmed, so write a,b, not a, b.
// Loading fails when SEMENGINE_NATS_USERNAME, SEMENGINE_NATS_PASSWORD or
// SEMENGINE_NATS_TOKEN is set and not empty, naming the variable: those
// credentials are not applied yet.
//
// # Which files LoadFile reads
//
// The path must end in .json or .json5; the content is read as plain JSON
// either way. A relative path must stay inside the current working directory
// once . and .. are resolved. An absolute path is not confined to any
// directory, but is refused if a name in it contains "..". Symbolic links are
// followed, so a link to a regular file is read wherever that file is. A
// directory or device is refused.
//
// # Sharing a configuration
//
// SafeConfig wraps a Config for concurrent use. Get returns a deep copy.
// Mutate holds the write lock from the read to the swap, so use it, not Get
// followed by Update, to change part of a configuration another goroutine may
// also change.
//
// # The configuration manager
//
// Manager keeps a deployment's configuration in a NATS key-value bucket, the
// configuration bucket, so it outlives the process and another process can
// change what the next boot runs. BucketName names the bucket from the
// document's platform.org and declared platform.id:
// semengine_config_<org>_<stem>.
//
// Start(ctx) does its startup work under ctx: it acquires the bucket,
// establishes the deployment's platform identity from the bucket's identity
// record (ADR-104), decides whether the file or the bucket wins, and opens the
// watches. It refuses a nil or ended ctx, and refuses every Start after the
// first with errs.ErrAlreadyStarted. Ending ctx after Start returned stops
// nothing (ADR-113): the watches run until Stop.
//
// Stop(ctx) closes every channel the Manager handed out, stops every watch and
// waits for the Manager's goroutines. It refuses a nil ctx; any non-nil ctx
// (live or already ended) initiates teardown at once and bounds only the join
// wait, returning nil once all goroutines exit or ctx's error if ctx ended
// first so a later Stop tries again. Pass a fresh bounded context on shutdown
// so watches have a graceful drain budget:
//
//	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
//	defer cancel()
//	err := mgr.Stop(stopCtx)
//
// Which copy wins at Start: on a first boot, and when the file's version is
// newer than the bucket's version key (CompareVersions), Start writes the
// file to the bucket. Otherwise (equal versions, an older file, or either
// version not a semantic version, such as 2026.01.05 with its leading zeros,
// a file with no version among them) the
// bucket wins: its services and components replace the file's, so one deleted
// at run time stays deleted. A missing version key, and a stored version that
// fails to decode into a string, such as a number (logged as a warning),
// compare as 0.0.0, so a file at 1.0.0 wins; a stored string that is not a
// semantic version selects the bucket, and so does a stored null, which
// decodes as an empty string. A stored model_registry replaces the file's; a
// stored nats is decoded over the file's nats section, so a key it leaves out
// keeps the file's value. Server URLs can carry a credential: Start writes the
// nats section without them, and ignores any in a stored value with a warning,
// so GetConfig always returns the file's. The stored platform key is a copy for
// readers and is never applied. nats and model_registry are one key each: Start ignores a
// key such as nats.x and logs a warning naming it. Start writes the version
// key last, so a write cut short leaves the old version, or none; the next
// boot writes again only when the file's version is newer than that. A file
// with no version, or 0.0.0, is not, and selects the partly written bucket.
//
// Writing a newer file also removes the stored services, components and model
// registry it does not have, after one warning that names them, and before the
// version key. To keep one, such as a component PutComponentToKV added, copy it
// into the file before raising its version. Any other key stays.
//
// Each service and component name must be one NATS KV key token once its
// spaces are written as '_': no '.', '*' or '>'. A name with a space is kept
// under its key's name from Start on, so GetConfig reports a file component
// "a b" as "a_b", and two names that map to one key are refused.
//
// Start fails closed. It returns an error and leaves every writer refusing
// when a name or value cannot be written, the bucket cannot be listed or
// read, a stored services, components, nats or model_registry entry does not
// decode or makes the configuration invalid, a stored services, components,
// nats or model_registry entry sets a key loading refuses, a write to the
// bucket or a removal from it fails, or a watch does not open. The error names the key or, for an
// invalid configuration, the setting. A refused name or value is found before
// the bucket is touched, so nothing is written, not even the identity record.
// A failed Start rolls back what it acquired before returning; if that
// rollback fails, its error is joined into Start's and the rest of the
// cleanup is kept for Stop, so a caller installs its bounded Stop before
// calling Start.
//
// PutComponentToKV and DeleteComponentFromKV change the components the next
// boot runs. A put first checks the whole configuration with the component in
// it, and stores nothing when that fails; two Managers on one bucket can still
// store components that conflict. They update GetConfig before they return; a put whose key the
// watcher has already applied at a newer revision keeps that newer value, and
// no watcher event is applied between a delete reaching the bucket and its
// removal from GetConfig, so a delete never erases a later put. A component
// put this way is removed by the next newer file that does not have it. They
// never start, stop or restart a running component. WatchModelRegistry delivers the model
// registry each time its key changes.
//
// A key family (NewKeyFamily, WithKeyFamily) hands another owner the keys
// "<prefix>.<name>" in the same bucket, the prefix being one token or several
// and the name one: its handler receives the entries
// present when Start opened its watch, then each put and delete, and its Get,
// Put, Create, Delete and Names reach only those keys. ParentNames lists the
// keys one token below the prefix's parent. The Manager never decodes a
// family's values. A prefix whose first token the Manager uses itself
// (services, components, platform, nats, model_registry, platform_identity) is
// refused.
//
// KeyFamily.WaitInitial returns nil once the handler has received the family's
// complete initial set, deletes included, with no write to the family in
// between. It reads the family's last stream sequence before the watch opens
// and again after its initial entries, and fails when they differ: a write to
// the family ran while the process started, the error names both sequences,
// and a restart takes a fresh snapshot. It fails too when the watch ends or
// the Manager stops first, or when its context ends. An empty family
// completes. Not covered: messages removed from the bucket's stream outside
// the key-value API (nats stream purge, rmm), an operator act.
//
// # Streams
//
// StreamsManager.EnsureStreams creates or repairs the JetStream streams a
// Config needs: the framework's own, those in its streams section, and those
// its components' JetStream output ports imply. Every stream must declare a
// finite max_age, a max_bytes above zero and a discard policy, unless it is
// declared archival. MAX_DELIVERY_EVENTS has fixed bounds: an entry that names
// it, in streams or archival_streams, is refused. A max_age or duplicates that
// is written must be a duration on every stream, and replicas must not be
// negative. An entry that lists no subjects keeps the framework's on a framework
// stream and leaves those of any other existing stream as they are. A listed
// subject must be well formed and must not overlap another in the list or a
// subject of another stream, the framework's included. A stream
// policy field a configured JetStream port sets must have the same value in the
// declaration that decides the stream, and that declaration's subjects, when it
// has any, must capture an output port's subjects and share one with each of an
// input port's. Config.Validate checks all of this without a server (ValidateStreamDeclarations).
// When the declaration has no subjects, EnsureStreams compares an output port with
// the stream on the server, before it creates or changes any stream.
//
// The package README gives an example document and the rules in full.
package config
