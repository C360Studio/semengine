# Tasks: port-36-maxdelivery

One PR. Gates per code task: `task verify` on a clean tree. Each new test is seen to fail (a new symbol's test fails
to build) before the code it covers. Premises are at base `4b4b499d`; pin cites at `8b99efe9`.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The observer (`internal/maxdelivery`)

- [x] 2.1 Decode (pin `observer.go:26-106`, names per D3). Tests first: `TestDecodeAdvisory` (pin table, carried) and
      `FuzzDecodeAdvisory` (never panics; an accepted notice has type `io.nats.jetstream.advisory.v1.max_deliver`, a
      non-empty ID, stream and consumer, a non-zero time, sequence and delivery count, and a subject equal to the
      prefix, stream and consumer; a refused one has one of the four reasons). Check: `task verify`.
- [x] 2.2 Handling and metrics (D3, D4, D5): count and log a valid notice, then acknowledge; count, log and acknowledge
      a malformed one; count a failed acknowledgement by operation (`ack_valid`, `ack_poison`); no `telemetry`
      interface, no NAK. Collectors through `metric.RegisterOrGet` under `max-delivery-observer`; a nil registry
      registers nothing. Tests first: `TestHandleMessageDisposition` (each case on a real registry and a recorded
      message: valid acked once after the counter reads 1; malformed acked once, decode counter by reason; each ack
      failure counted), `TestOccurrenceLabelsStayBounded`, `TestNilRegistryStillLogs`. Premises:
      `metric/registry.go:29`, `processor/graph-index-spatial/metrics.go:27-50`. Check: `task verify`.
- [x] 2.3 Start and stop (D2, D8): bind `semengine-max-delivery-observer` on `MAX_DELIVERY_EVENTS` through
      `ConsumeInternalStreamWithConfig` (filter `$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>`, deliver all, explicit
      ack, no delivery limit, no stream creation); stop by draining and joining with `WaitConsumerHandlers`, keeping the
      durable. Add `internal/maxdelivery/observer.go` to `policyEntryPointAllowlist`
      (`internal/harness/contract/consumerpolicy_test.go:41-45`) and its comment. Integration tests (shared server
      through `natsfixture.Open`; `config.NewStreamsManager(...).EnsureStreams` first):
      `TestParkedMessageIsRecordedAndCounted` (the matrix row's proving test: a consumer with `MaxDeliver: 3`, the
      default of `component/port_jetstream.go:129`, NAKs each delivery of one message; the stream holds its notice and
      the counter for that stream and consumer reads 1),
      `TestNoticeRetainedUntilObserverStarts`, `TestObserverDeliveryIsUnlimitedAndStopKeepsTheDurable`,
      `TestTwoObserversShareOneDurable`, `TestSecondObserverOnOneConnectionRefused` (the first keeps counting),
      `TestStartRefusedWhenCaptureStreamIsMissing` (matches `natsclient.ErrStreamNotVisible`; nothing held),
      `TestStopJoinsHandlers` (after a nil Stop no handler runs and a new observer starts on the same connection).
      Each wait is `probe.Await` under `t.Context()` (`internal/harness/probe/await.go:21`) on server state or the
      observer's log record; no wall-clock wait and no deadline of the test's own (D6). Premises:
      `natsclient/stream.go:477-624`,
      `natsclient/owned_delivery.go:216-232`. Check: `task verify`.
- [x] 2.4 Embedded-server tests (D6; `// Own server:` with the reason on the line above each start):
      `TestRestrictiveAuthorizationRuntimeContract` (pin `runtime_integration_test.go:34-167`, subjects renamed; a
      context bound only on the one call that must fail; the missing consumer-create case fails Start and the client
      logs the denied subject, D2) and `TestThreeNodeClusterReplicasOneRetainsAndHandlesOccurrenceOnce` (pin `:169-231`;
      convergence awaited with `probe.Await`, not the pin's 10 s timer at `:370`). The cluster's ports are picked
      without binding, closing and binding again, or the cluster starts again once with fresh ports on "address already
      in use"; `notes/2.4.md` records which, and if neither holds, stops for the owner (ruling (b) option 3). Keep or
      update the `streamAssignmentBudget` reference in `natsclient/stream.go:294`. Check: `task verify`.
- [x] 2.5 Package `doc.go` and `README.md`: what is counted and logged, at least once, one durable per account, the
      NATS subjects a restricted user needs, `"enabled": false`. Check: `task docs:check`.

## 3. The service (`service`)

- [x] 3.1 `NewMaxDeliveryObserverService` (D1, D4): config `{}` decoded strictly (unknown key, key in another letter
      case refused); nil dependencies and nil NATS client refused at construction, naming them; `BaseService` and
      `internal/lifecycleguard`; `RegisterAll` registers `max-delivery-observer`; `ResolveServiceConfigs` adds it
      enabled with `{}` when absent. Tests first: `TestMaxDeliveryObserverIsRegisteredAndOnByDefault`,
      `TestMaxDeliveryObserverCanBeDisabled`, `TestMaxDeliveryObserverRefusesAnIncompleteConstruction`; update the
      tests whose compositions now include it (`service_configs_test.go`, `register_test.go`, and each
      `ConfigureFromServices` call in `service/*_test.go` with no NATS client or stream: disable it beside `metrics`).
      Premises: `service/register.go:19-37`, `service/service_configs.go:86-90`, `service/heartbeat.go:66-200`. Check:
      `task verify`.
- [x] 3.2 Integration: `TestMaxDeliveryObserverPassesTheLifecycleSuite` (the failing factory builds the service on a
      closed client, whose Start is refused at once, `natsclient/stream.go:494-495`, while the other checks use the
      shared server with the stream) and
      `TestDefaultCompositionCountsAParkedMessage` (`EnsureStreams`, `RegisterAll`, `ConfigureFromServices` with no
      services section, `StartAll`, one parked message counted on the injected registry; `StopAll` leaves the
      durable). Check: `task verify`.
- [x] 3.3 The smoke stack (`internal/smoke/stack_integration_test.go:281-324`) boots with the observer on by default
      and the test asserts the durable `semengine-max-delivery-observer` exists after `StartAll`. Check: `task verify`.

## 4. Ledger and docs

- [x] 4.1 Ledger row `internal/maxdelivery` (`adapt`, `known_risks` naming `class:port-refactor` and #36, `contract`
      citing the matrix row, `proving_tests` naming 2.3's `TestParkedMessageIsRecordedAndCounted`); the
      `storage/objectstore` row's "#36 owns making it visible" (`docs/admission-ledger.yaml:3961-3963`) says the
      observer counts it. Check: `task verify` (`task ledger:check`).
- [x] 4.2 `docs/contract.md:129-133` (the counter and log line exist; on by default), `docs/repository-map.md:13` and
      its `service/` and `internal/` rows, `service/README.md` and `service/doc.go` (RegisterAll's list, the defaults),
      the object-store delta. Check: outside `openspec/changes/`,
      `git grep -n 'no metric for parked\|Not yet present: .internal/maxdelivery\|not reported (#36)'` is empty;
      `task docs:check`.

## 5. Issues, review, archive

- [x] 5.1 Comments on #195 (this package's site is on `natsfixture.Open`; #943 relies on it) and #859, as design
  § Issues says; URLs recorded here.
  #195: <https://github.com/C360Studio/semengine/issues/195#issuecomment-7602369368>;
  #859: <https://github.com/C360Studio/semengine/issues/859#issuecomment-7602369741>.
- [x] 5.2 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  <https://github.com/C360Studio/semengine/pull/940#issuecomment-7622439095> (codex gpt-6-astra high, APPROVE at
  7d83cffb).
- [x] 5.3 Sync the spec deltas to `openspec/specs/` checked against the code, and archive as the last content commit.
  The synced `service-lifecycle` scenarios say what the tests do (`notes/3.2.md`): the lifecycle suite's failing
  factory is a closed client, and the consumer-shaped boot's configuration names no observer but turns `metrics` off
  and gives the service manager port 0, since tests bind no fixed port. The change's own delta keeps its judged text.
  Check: `task spec:check`.
