# natsclient

A NATS client for SemEngine. It wraps nats.go, keeps nats.go's automatic reconnection, and adds
helpers for JetStream streams, consumers and key-value buckets.

## Overview

The natsclient package wraps the NATS Go client (nats.go) and keeps nats.go's automatic
reconnection with natsclient's settings: unlimited attempts (`WithMaxReconnects`) and a `ReconnectWait` of 2 s
(`WithReconnectWait`). How soon each attempt comes is not promised. While nats.go reconnects, `Publish`,
`RequestClassified` and `Subscribe` return `ErrNotConnected` at once, and key-value calls wait for their
context (probe P15).

Every call that waits for the server takes a context, and the context ends that wait (P13). It does not end a call
held behind a write the server is not reading. Such a call waits up to nats.go's write timeout for each write ahead of
it (one minute by default; `WithWriteTimeout` sets it), or until `Close` closes the socket (P13, P14, P17). `Connect`
returns within its context, and so does `Close` on a connection the client dialled (`TestConnectEndsWithItsContext`,
`TestCloseEndsAHeldWrite`).

[ADR-112](../docs/adr/112-natsclient-contract.md) records what natsclient promises over nats.go, and the test or probe
behind each promise. A probe is a program with its source, command, versions and output; ADR-112's
Status names where each one is recorded.

This package is the foundation for all NATS communication in SemEngine, providing both core pub/sub
functionality and advanced features like JetStream streams, consumers, and Key-Value stores. The client handles
connection lifecycle management automatically, allowing applications to focus on business logic rather than connection
state management.

## Installation

```go
import "github.com/c360studio/semengine/natsclient"
```

## Core Concepts

### Connection Lifecycle

Connection states transition through: Disconnected → Connecting → Connected → Reconnecting (on failure) → Connected.
The client handles all transitions automatically. With a finite `WithMaxReconnects`, nats.go closes the connection once
its attempts run out; the client keeps it installed and reports Disconnected, and `Connect` refuses with
`errs.ErrAlreadyStarted`. A Client connects once; recovery is a new Client
(measured at 0 by `TestIntegration_ReconnectionIsRedial`; above 0 not promised).

### KVStore Abstraction

A high-level abstraction over NATS KV providing automatic CAS (Compare-And-Swap) retry logic, JSON helpers, and
consistent error handling for configuration management scenarios.

### Handler contexts and handler panics

The context passed to `ConsumeStreamWithConfig` and `ConsumeInternalStreamWithConfig` bounds the consumer's setup
only. Each handler's context descends from a context the client owns for that consumer, which it cancels when `Close`
begins; `Close` still waits for every handler to return. `ConsumeStreamWithConfigContexts` takes a second context,
`handlerCtx`, when the caller wants to choose the handlers' parent itself.

`Subscribe` and `SubscribeForRequests` follow the same rule: the context bounds setup only, and each handler's context
descends from a context the client owns for that subscription, not from the context given to the call. Ending the call's
context after it returned does not end a handler. The client cancels that context after `Close` has begun, including
when the subscription was already unsubscribed while a handler still runs; it also cancels it once delivery has ended
and the last handler has returned. `Unsubscribe` alone cancels nothing. A `Subscribe`
handler's context also carries the trace from the message's headers (none from the call's context) and ends after 30
seconds. `Subscription.Drain(ctx)` returning nil proves every running handler has returned; `Unsubscribe` stops
delivery but does not wait for a running handler.

A panic in a message handler is recovered, logged at error level with the message's subject, and counted on the
JetStream error metric as operation `handler_panic`. What happens to the message depends on the call:

- **A JetStream consumer's handler:** the message is Nak'd (`TestSafeHandleMessageRecoversPanicNaksLogsAndCounts`). A Nak
  that fails is logged with the panic. The server redelivers a Nak'd message
  (`TestIntegration_ConsumeStreamWithConfig_Nak`).
- **A `Subscribe` handler:** the message is lost, because core NATS keeps no copy. The log line holds the stack, and the
  subscription goes on with its next message (`TestIntegration_SubscribeHandlerPanicIsRecovered`). No reply is sent, so
  a requester waits until its own timeout unless the handler had already replied.
- **A `SubscribeForRequests` handler:** as for `Subscribe`, and the requester gets an error of class `fatal` without a
  code (`TestIntegration_RequestHandlerPanicIsAnswered`). It says that the handler panicked and nothing of the panic. Do
  not send the request again blindly: the handler may have done part of its work.

A handler that panics stops where it is. Release locks with `defer`: one that is still held after a panic blocks every
later call that needs it. Two things still end the process: a panic in a goroutine that the handler started, and an error
the Go runtime does not let a program recover, such as concurrent map writes.

A handler that returns without settling its message is not Nak'd for it. The server redelivers such a message when
its ack wait ends, as `TestIntegrationConsumeDeliveryWithHeartbeatStoppedRenewalUsesBackOff` shows for a consumer with
`BackOff`. For a plain consumer handler, that redelivery is not measured here.

### Request handlers run one at a time

One `SubscribeForRequests` subscription calls its handler for one request at a time; the next request waits until the
handler has returned (`TestRequestHandlerRunsOneRequestAtATime`). Separate subscriptions do not wait for each other, even
on one client (`TestHeldRequestHandlerDelaysOnlyItsOwnSubscription`). State that only one subscription's handler uses
therefore needs no lock against another call of it. State that two subscriptions reach does need one, also when both were
given the same function.

What the handler returns is the reply, sent when it returns. It cannot return first and reply later: a handler that
starts a goroutine and returns `nil, nil` has answered with an empty success, and its context has ended.

A slow handler therefore delays every later request on its subscription, so keep handlers short. A caller can time out
while its request is still queued, and the handler runs for that request all the same, because a NATS request does not
carry the caller's deadline (`TestHeldRequestHandlerDelaysOnlyItsOwnSubscription`).

### Distributed Tracing

All publish and request methods automatically propagate W3C-compliant trace context. If no trace exists in the context,
one is auto-generated, ensuring every message can be correlated across services.

**Headers injected:**

- `traceparent` - W3C Trace Context format (`00-{trace_id}-{span_id}-{flags}`)
- `X-Trace-ID`, `X-Span-ID`, `X-Parent-Span-ID` - Simplified headers for compatibility

## Usage

### Basic Example

```go
// Create and connect to NATS
client, err := natsclient.NewClient("nats://localhost:4222")
if err != nil {
    return err
}

ctx := context.Background()
err = client.Connect(ctx)
if err != nil {
    return err
}
defer client.Close(ctx)

// Publish a message
err = client.Publish(ctx, "subject.name", []byte("message data"))

// Subscribe to messages
sub, err := client.Subscribe(ctx, "subject.*", func(msgCtx context.Context, msg *nats.Msg) {
    // Handle message
    fmt.Printf("Received: %s\n", string(msg.Data))
})
```

When `Subscribe` returns, the server has read the subscription, so a request from another connection finds it, unless
the server refused it. A refusal is not returned as an error. A client that connected with `Connect` logs it, and a
client built with `WithMetrics` also counts it on `semengine_nats_server_refusals_total`, labelled `reason`
(`permission_violation` or `max_subscriptions_exceeded`). The count can rise after `Subscribe` has returned. A
publish the server refuses is counted the same way.

### Advanced Usage

```go
// Create client with options
client, err := natsclient.NewClient("nats://localhost:4222",
    natsclient.WithMaxReconnects(-1),  // Infinite reconnects
    natsclient.WithReconnectWait(2*time.Second),
)

// JetStream operations
js, err := client.JetStream()
stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
    Name:     "EVENTS",
    Subjects: []string{"events.>"},
})

// Key-Value store with CAS
bucket, err := client.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{
    Bucket: "config",
})

kvStore := client.NewKVStore(bucket)
err = kvStore.UpdateJSON(ctx, "service.config", func(config map[string]any) error {
    config["enabled"] = true
    return nil
})
```

### Logging in and TLS

A client logs in one way:

| The NATS server asks for | Option |
| --- | --- |
| a user name and password | `WithCredentials(username, password)`, or `nats://user:password@host:4222` |
| a token | `WithToken(token)`, or `nats://token@host:4222` |
| an NKey (a key pair used instead of a password) | `WithNKeySeedFile(path)`, the file that holds the key's seed |
| a credentials file (a signed user token and its key, as `nsc` writes it) | `WithCredentialsFile(path)` |
| a client certificate, its own CA, or both | `WithTLSConfig(config)`, beside any of the above or alone |

- `NewClient` refuses two ways to log in and names both, because which one would be used depends on the two. A login
  in the URL of any server in the list counts. The one pair it lets through is a login in a URL with `WithCredentials`.
- `NewClient` also refuses an empty value, and a credentials or seed file that it cannot read or that holds no usable
  key. No error or log line holds a secret.
- With `WithTLSConfig`, `Connect` fails on a server that offers no TLS.
- **Renew a credentials file before it expires.** The client reads the file again at each reconnect, so a file renewed
  in time is picked up (`TestRenewedCredentialsFileIsUsedOnReconnect`). If it is not renewed, expect the client to stop
  reconnecting: it then reports `StatusDisconnected`, and the program has to be restarted. When nats.go stops is not
  promised.
- A new token, NKey or certificate needs a restart.

A program that loads its settings with [`config`](../config/README.md#logging-in-to-nats-and-tls) gets these options
from the file.

### Tracing

```go
// Traces are auto-generated - no action needed for basic tracing
err := client.Publish(ctx, "events.user", data)

// Explicit trace context
tc := natsclient.NewTraceContext()
ctx = natsclient.ContextWithTrace(ctx, tc)
reply, err := client.RequestClassified(ctx, "service.action", data, 5*time.Second)

// Extract trace from incoming message
tc = natsclient.ExtractTrace(msg)
if tc != nil {
    // Create child span for downstream calls
    childCtx := natsclient.ContextWithTrace(ctx, tc.NewSpan())
    err = client.Publish(childCtx, "downstream.subject", response)
}
```

## API Reference

### Types

#### `Client`

Main client type providing NATS connectivity.

```go
type Client struct {
    // Internal fields not exposed
}
```

#### `KVStore`

High-level KV operations with built-in CAS support.

```go
type KVStore struct {
    // Internal fields not exposed
}
```

#### `KVOptions`

Configuration for KV operations behavior.

```go
type KVOptions struct {
    MaxRetries            int           // Maximum CAS retry attempts (default: 10)
    RetryDelay            time.Duration // Initial delay between retries (default: 10ms)
    Timeout               time.Duration // Ends the wait for the server's answer, not a held write (default: 5s)
    MaxValueSize          int           // Maximum size for values (default: 1MB)
    UseExponentialBackoff bool          // Enable exponential backoff with jitter (default: true)
    MaxRetryDelay         time.Duration // Maximum delay between retries (default: 1s)
}
```

### Functions

#### `NewClient(url string, opts ...ClientOption) (*Client, error)`

Creates a new NATS client with the specified server URL and options.

#### `(c *Client) Connect(ctx context.Context) error`

Establishes connection to NATS server.

#### `(c *Client) Publish(ctx context.Context, subject string, data []byte) error`

Publishes a message to the specified subject.

#### `RequestWithRetryClassified`

`(c *Client) RequestWithRetryClassified(ctx context.Context, subject string, data []byte, timeout time.Duration,
retryCfg retry.Config) ([]byte, error)`

Sends a request like `RequestClassified` and, under `retryCfg`, sends it again only when an attempt got no reply. A
reply of any kind ends the call, so a handler's error reply comes back with its class, code and detail and is never
retried. A request that got no reply may still have reached the handler, so the handler can receive it once for every
attempt `retryCfg` allows. Use it only for a non-graph operation whose contract allows that many deliveries.

#### `WaitForBucket`

`(c *Client) WaitForBucket(ctx context.Context, name string, timeout time.Duration) (jetstream.KeyValue, error)`

Returns the key-value bucket `name`, for a bucket another component creates at its own startup. `timeout` is how long
the wait may take; zero or less is refused as invalid. The bucket is looked up at once and then again 500 ms after each
failed lookup, until `timeout` has passed or `ctx` ends. Each lookup's context ends after 5 s, so one the server does not
answer is followed by another while time remains. A lookup behind a write the server is not reading is held as every
other call is (see the overview), so it can outlast the 5 s, `timeout` and `ctx`.

When the wait fails, the error names the bucket and says why. Test it with `errors.Is`:

- `context.DeadlineExceeded`: the time ran out. `context.Canceled`: `ctx` was cancelled.
- `jetstream.ErrBucketNotFound`, `ErrNotConnected` or another error: what the last lookup failed with, beside the above.

An error that ends in `last check: context deadline exceeded` means the server did not answer the last lookup. One cause
is a missing permission: the server does not answer a request the user may not publish. Look for a `NATS error` log line
with `permissions violation`, which the client writes for each refusal.

#### `NewKVStore`

`(c *Client) NewKVStore(bucket jetstream.KeyValue, opts ...func(*KVOptions)) *KVStore`

Creates a KVStore instance for high-level KV operations.

`Keys`, `KeysByPrefix` and `KeysByFilter`, and the function `FilteredKeys`, name every matching key that exists from the
call's start to its end, whatever is written meanwhile, or return no keys and an error, with the exceptions below. A key
created or deleted during the call may be named or not. nats.go's own listings can leave out a key that is overwritten
while they run, so each listing here ends with a check. It asks the server where the newest matching entry is, by
creating and deleting one consumer. When that entry was written after the last one the listing received, it asks for all
matching key names and reads on until each key it lacks has arrived and that entry is passed. The newest entry received
of a key decides. The check asks for no value, and uses only the permissions that opening and watching the bucket
already need.

- **A connection that drops while a bucket that keeps several versions of a key is listed** is not covered, nor is
  another interruption after which nats.go resumes the watch, such as missed heartbeats. Old versions then arrive again.
  The check corrects them when nothing is written meanwhile and it found the newest entry, but the list can still leave
  out a key that exists, or name a deleted one, without an error. That can happen when keys are overwritten at that
  moment. It can also happen with no writes, when the check's consumer finds no place or nothing had arrived before the
  check. A bucket with `History: 1` is not affected. In SemEngine it can meet the configuration bucket, which is listed
  at boot and by `config.KeyFamily.Names`, and the storage report.
- The bucket must be opened through the client (`CreateKeyValueBucket`, `GetKeyValueBucket`, `WaitForBucket`) or through
  `kvcatalog.OpenCatalogReader`. One opened with nats.go itself, or wrapped in a type of your own, is listed without the
  check.
- A bucket that mirrors another is not covered. One that mirrors a bucket of the same account is listed as empty,
  without an error, though it holds the other's entries.
- The check has the listing's own time limit, 5 s for a `KVStore`. While its keys are being written, a listing of
  150,000 keys took up to 0.5 s and one of 600,000 up to 3.7 s on one machine. Near that size, or on a slower machine, it
  can fail with an error. More than 100,000 names come in several replies, and 1,000 or more names removed between two
  of them also fail it.
- `FilteredKeys` has only its caller's context. **With no deadline it can wait without end**, until it is cancelled: when
  the server does not answer the check, or when a key it named, or the last matching entry, was purged from the stream
  without a deletion marker.

In four setups a listing can fail that would succeed without the check:

- **A limit on consumers with no place to spare**, set for the stream, for the account, or as the server's default. The
  check's consumer can take the place that another listing's watch needs, and that listing fails with `maximum consumers
  limit reached`. Leave one place more for each listing that runs at the same time. For a user who may not delete
  consumers, leave one for each listing made in 6 s, because the server keeps the check's consumer that long.
- **A leaf node between the client and the bucket's server.** The key names come in one message, 7.9 MB for 66,000 long
  keys. A leaf node closes its link when a message is larger than its `max_payload`, 1 MB by default. A listing of a
  large bucket that is being written therefore **cuts the link for every client behind that leaf node**, whether they
  list anything or not, and fails when its time is up. Raise `max_payload` on the leaf node above the size of the names.
- **A `max_pending` smaller than the names.** The server then disconnects the client as a slow consumer. The default,
  64 MiB, is enough for 100,000 entity IDs, and [docs/boot.md](../docs/boot.md) asks for more.
- **A bucket with more than one replica.** The promise is not made for it: a server that is behind can answer the check,
  and a key is then left out. When the bucket's leader changes during the check, the listing can fail when its time is
  up.

#### `KeysByPrefixDirect`

`(c *Client) KeysByPrefixDirect(ctx context.Context, bucket, prefix string) ([]string, error)`

Returns the live keys under `prefix` (ending in `.`) in the bucket of that name, in no promised order. It asks the
server for them in one request, so it costs what the keys it returns cost. `KVStore.KeysByPrefix` walks the bucket and
slows as the bucket grows. Use it for a prefix that usually holds few, small entries, since the reply carries their
values; use the listing for the rest.

- When the server declines, the call lists the bucket instead. nats-server 2.15.4 declines past 1,024 entries, counting
  the markers deleted ones leave, and nats-server 2.10 declines every such request. The reason is logged at debug level,
  and a client built with `WithMetrics` counts it on `semengine_nats_direct_read_fallbacks_total`, labelled `reason`
  (`too_many_results`, `no_responders` or `other`). A count that keeps rising under `too_many_results` means the prefix
  holds too many entries for this call to help.
- A reply cut short is an error, never a partial list. The complete set of keys must arrive within 5 s, or before `ctx`
  ends if that is sooner, or the call fails. After a listing, the call can return later than that: it first stops the
  listing's watcher, which that limit does not cover (`TestKVStoreFilteredStopIsSynchronous`). For a user who may not
  publish to `$JS.API.CONSUMER.DELETE.KV_<bucket>.>` it returned its keys 5 s late, measured with nats-server 2.15.4 and
  nats.go 1.56.0.
- A NATS user limited to listed subjects must be allowed to publish to `$JS.API.DIRECT.GET.KV_<bucket>`. The server
  sends such a user no reply, so the call fails when its time is up, and the client logs the refused subject.

#### `UpdateJSON`

`(kv *KVStore) UpdateJSON(ctx context.Context, key string, updateFn func(map[string]any) error) error`

Performs CAS update on JSON data with automatic retry on conflicts.

#### `IsKVTombstone`

`IsKVTombstone(operation jetstream.KeyValueOp) bool`

Reports whether a KV watch entry removes its key: a delete or a purge. Both arrive with an empty value, so a
watcher that handles a removal checks this one predicate rather than testing for a delete and forgetting the purge.

### Logging

`WithLogger(logger *slog.Logger) ClientOption` sets the logger for debug output.

When a subscription's messages arrive faster than the program takes them, nats.go drops the ones its buffer cannot
hold and the client logs `NATS error` at error level with `error="nats: slow consumer, messages dropped"`. The line
says which reader fell behind:

| Attribute | Meaning |
| --- | --- |
| `subject` | What the subscription listens on. For a KV watch this is a random inbox, which names nothing |
| `dropped`, or `dropped_available=false` | Messages this subscription has dropped so far, when nats.go can tell |
| `stream`, `consumer` | The JetStream stream and consumer that feed it. The stream of a KV bucket is `KV_` and the bucket's name |
| `consumer_available=false` | The names could not be had: not connected, no answer, the consumer is gone or is being made again |

A plain NATS subscription has neither a stream nor a consumer, so its line has none of the last three. To get the names
the client sends the server one request for each such line and waits for the answer, by default up to 5 s. It can wait
longer while the server is not reading the connection, and until then nats.go reports nothing else, a reconnect included.

## Architecture

### Design Decisions

**Context-First API**: every call that waits for the server, except `RTT`, takes a `context.Context` first, and the
context ends that wait (P13, P18). It does not end a write the server is not reading (see the overview).

**KVStore Abstraction**: Created high-level KV abstraction with built-in CAS retry logic to eliminate code duplication
across services. Centralizes revision conflict handling and retry logic.

### Integration Points

- **Dependencies**: NATS server (2.x compatible)
- **Used By**: Code that needs NATS messaging
- **Data Flow**: `Application → Client → NATS Connection → Server`

## Configuration

### Connection Options

```go
WithMaxReconnects(-1)              // Infinite reconnects (default: -1)
WithReconnectWait(2*time.Second)   // Wait between reconnects (default: 2s)
WithTimeout(10*time.Second)        // Connection timeout (default: 5s)
WithWriteTimeout(10*time.Second)   // How long one write may wait for the server to read it (default: 1m, nats.go's)
WithPingInterval(10*time.Second)   // How often nats.go sends the server a PING (default: 30s)
WithLogger(logger)                  // Enable debug logging
WithMetrics(registry)               // Record JetStream and server-refusal metrics on registry
```

Give each client its own metrics registry. A registry holds one client's JetStream series: its stream and consumer
gauges are set from what that client reads from the server. A second client on the same registry writes the same
collectors, so the two overwrite each other's gauges, and which client's value a scrape shows is not promised. No
configuration we know of runs two clients on one registry.

At nats.go v1.55.0, a write the timeout ends partway closes the socket, and nats.go reconnects
(`TestWriteTimeoutAndPingIntervalOptions`). How soon the
connection carries messages again is not promised. `WithPingInterval` sets how soon nats.go finds a silent server
when no write is held; while a write is held its check does not fire. Each option refuses a value that is not
positive.

## Error Handling

### Error Types

```go
var (
    ErrNotConnected       = fmt.Errorf("not connected to NATS: %w", errs.ErrConnectionLost)
    ErrKVKeyNotFound      = errors.New("kv: key not found")
    ErrKVRevisionMismatch = errors.New("kv: revision mismatch (concurrent update)")
    ErrKVMaxRetriesExceeded = errors.New("kv: max retries exceeded")
    ErrKVSkipWrite        = errors.New("kv: update callback skipped the write")
)
```

### Error Detection

```go
// Check specific errors
if errors.Is(err, natsclient.ErrNotConnected) {
    // The client is not connected; try again later
}

// KV conflict detection
if errors.Is(err, natsclient.ErrKVRevisionMismatch) {
    // Handle concurrent update
}

// Helper functions for NATS errors
if natsclient.IsKVNotFoundError(err) {
    // Key doesn't exist
}
```

### Skipping a write

`ErrKVSkipWrite` is not returned by the client. An update callback returns it, wrapped or not, to say that the read
value needs no change. That run writes nothing, the value returned beside the error is ignored, and the call returns
no error: `UpdateWithRetryRead` and `UpdateWithRetryRev` return revision 0, and `UpdateWithRetry` and `UpdateJSON`
return nil. No write ever commits at revision 0, so `(0, nil)` means the callback skipped.

`UpdateWithRetryRead`'s callback also gets the revision the bytes were read at, or 0 when the key is absent (never
written, deleted or purged). A caller that decides to skip keeps that revision from the callback's argument; the
call's result is only ever the revision of its own write.

```go
var readAt uint64
committed, err := kv.UpdateWithRetryRead(ctx, key, func(current []byte, revision uint64) ([]byte, error) {
    readAt = revision
    if alreadyApplied(current) {
        return nil, natsclient.ErrKVSkipWrite
    }
    return apply(current), nil
})
// committed is 0 after a skip or an error; readAt is the revision the last run read.
```

## Testing

### Test Utilities

The package's integration tests start a real NATS server with `internal/harness/natsfixture`:

```go
// Start a disposable NATS server via testcontainers; its Stop runs on t.Cleanup
fixture := natsfixture.New(t)
if err := fixture.Start(t.Context()); err != nil {
    t.Fatal(err)
}

client, err := natsclient.NewClient(fixture.URL())
if err == nil {
    err = client.Connect(t.Context())
}
```

### Testing Patterns

- Uses real NATS server via testcontainers (no mocks)
- Tests actual behavior including connection lifecycle
- Thread-safe testing with proper synchronization

## Performance Considerations

- **Concurrency**: Thread-safe for concurrent use from multiple goroutines
- **Memory**: Scales with number of active subscriptions and consumers
- **Throughput**: Limited by network latency and NATS server performance

## Examples

### Resilient Publisher

```go
package main

import (
    "context"
    "log"
    "log/slog"
    "time"

    "github.com/c360studio/semengine/natsclient"
)

func main() {
    client, err := natsclient.NewClient("nats://localhost:4222",
        natsclient.WithMaxReconnects(-1),
        natsclient.WithLogger(slog.Default()),
    )
    if err != nil {
        log.Fatal(err)
    }
    
    ctx := context.Background()
    if err := client.Connect(ctx); err != nil {
        log.Fatal(err)
    }
    defer client.Close(ctx)
    
    // While nats.go reconnects, Publish returns ErrNotConnected at once, and the
    // loop tries again on its next tick. A nil error means the message is in
    // nats.go's buffer, not that the server has it (ADR-112).
    for {
        if err := client.Publish(ctx, "telemetry.data", []byte("sensor reading")); err != nil {
            log.Printf("Publish error: %v", err)
        }
        time.Sleep(time.Second)
    }
}
```

### Configuration Management with KV

```go
// Manage service configuration with optimistic locking
bucket, _ := client.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{
    Bucket:   "config",
    History:  5,
    Replicas: 3,
})

kvStore := client.NewKVStore(bucket)

// Atomic configuration update with retry
err = kvStore.UpdateJSON(ctx, "services.processor", func(config map[string]any) error {
    // This function may be called multiple times on conflict
    config["workers"] = 10
    config["timeout"] = "30s"
    return nil
})
```

## License

MIT
