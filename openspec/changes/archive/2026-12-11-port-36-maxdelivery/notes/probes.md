# Pin probes for port-36-maxdelivery

Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`, exported with `git -C <semstreams> archive 8b99efe9 | tar -x -C
<scratch>/pin36` (local only; nothing in either repository changes). The pin's `go.mod` says `go 1.26.3`; the runs
used `go1.26.4 darwin/arm64`, Docker 29.10.1. The integration file `observer_integration_test.go` starts the pin's
test container, `nats:2.12.4-alpine`; `runtime_integration_test.go` runs the pin's own `nats-server/v2` in process.

## P1. Unit tests

```text
$ go test -count=5 -shuffle=on -p 1 -cpu 1 ./internal/maxdelivery/
ok   github.com/c360studio/semstreams/internal/maxdelivery  0.263s
$ go test -race -count=1 ./internal/maxdelivery/
ok   github.com/c360studio/semstreams/internal/maxdelivery  1.317s
$ go test -count=1 -cover ./internal/maxdelivery/
ok   github.com/c360studio/semstreams/internal/maxdelivery  0.288s  coverage: 33.7% of statements
```

## P2. Integration tests

```text
$ go test -tags integration -count=1 -p 1 -v ./internal/maxdelivery/
--- PASS: TestStartFailsLoudlyWhenCaptureStreamIsMissing (6.38s)
--- PASS: TestCaptureBeforeObserverRestart (0.32s)
--- PASS: TestObserverEmissionFailureRedelivers (0.31s)
--- PASS: TestTwoObserversShareOneLogicalDelivery (0.83s)
--- PASS: TestDuplicateLocalObserverRejectsWithoutStoppingIncumbent (0.34s)
--- PASS: TestCaptureStreamIsBoundedDiscardOldOnFreshServer (0.25s)
--- PASS: TestCentralProvisionerReconcilesCaptureStream (0.29s)
--- PASS: TestHeldObjectStoreHandleFailsAfterBackingStreamSeal (0.25s)
--- PASS: TestRetryWhileStreamNotFoundToleratesARawAPIError (0.02s)
--- PASS: TestRestrictiveAuthorizationRuntimeContract (3.58s)
--- PASS: TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce (1.18s)
    runtime_integration_test.go:276: cold node meta layer current at observer start: true
--- PASS: TestThreeNodeClusterObserverStartsBeforeColdNodeAppliesAssignment (0.41s)
ok   github.com/c360studio/semstreams/internal/maxdelivery  13.668s
```

What these establish at the pin, and only there: a max-deliver notice is kept in `MAX_DELIVERY_EVENTS` while no
observer runs and delivered when one binds; the observer's consumer reports `MaxDeliver` -1; a second `Start` on one
client is refused while the first keeps handling; a missing stream fails `Start` after the visibility wait. The
cold-node test ran with the window it guards closed. Nothing here measures nats 2.15, the image this repository pins;
the port's integration tests are that measurement.

## P3. Lines the test rules refuse or question

`grep -n -E 'time\.Sleep|\.Skip\(|Skipf|SkipNow|//go:build|time\.After\(|Eventually|context\.WithTimeout'`:
`//go:build integration` at `observer_integration_test.go:1`, `runtime_integration_test.go:1` (allowed);
`time.After` at `observer_integration_test.go:170`, `runtime_integration_test.go:99`, `:226`; `require.Eventually` at
`runtime_integration_test.go:88`; `context.WithTimeout` at `observer_integration_test.go:65`, `:286`, `:320`,
`runtime_integration_test.go:47`, `:113`, `:129`, `:147`, `:171`, `:256`. No `time.Sleep`, no skip.

## P4. A refused permission on this tree (the reviewer's run, not the architect's)

Run by the independent reviewer of the design on this repository at `fd9ed2b4` (nats-server v2.15.3 embedded,
nats.go v1.56.0): a user denied `$JS.API.CONSUMER.CREATE.>` starts the internal consumer with a context that has no
deadline.

```text
elapsed=5.000715542s err=Client.ConsumeInternalStreamWithConfig: consumer policy operation failed failed: context deadline exceeded
ERROR NATS error ... Permissions Violation for Publish to "$JS.API.CONSUMER.CREATE.MAX_DELIVERY_EVENTS.semengine-max-delivery-observer..."
```

nats.go reports a denied publish only as an asynchronous error (`nats.go:4620-4621`), and the API request ends at
jetstream's default 5 s timeout (`jetstream/jetstream.go:461`, `:1277-1281`). The same shape appears in this tree at
`config/manager_lifecycle_integration_test.go:426-427`. The probe's source is the reviewer's; the PR comment that
records it is the reference to cite when the port's test lands.

## Not run

The lifecycle suite (`internal/harness/lifecycletest`): the pin's `Start` returns a stop function and has no
`Observe`; the port's service runs the suite (task 3.2). No design statement rests on the pin's stop beyond "Stop
leaves the durable", which `TestCaptureBeforeObserverRestart` (`:116-119`) shows.
