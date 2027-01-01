# transport-client Specification

## Purpose
The transport client is `natsclient`, the package that connects to NATS and wraps subscriptions, JetStream consumers
and requests. This capability states what a caller can rely on: what a publish acknowledgement does and does not
promise, when a consumed message is settled, that a nil context is refused before a call acts, that a handler panic is
recovered in a consumer and in a core subscription alike, that `Subscribe` and `SubscribeForRequests` return a
subscription only after the server has read its SUB, and what the callback of a retried `KVStore` update is given and
when it runs again. `Close` stays within the caller's deadline on a connection it dialled, refuses new work once it
begins, and returns nil only after every handler and background goroutine the client owns has returned.

## Requirements

### Requirement: Acknowledged is not durable on a memory stream

A publish acknowledgement from the client SHALL mean only that the server accepted the message into the stream's
storage class; the client SHALL expose the stream's storage class in its stream configuration, and a consumer of a
memory-backed stream SHALL NOT be promised the message across a server restart.

#### Scenario: Memory stream after restart

- **WHEN** a message is published to a memory-backed stream and acknowledged, and the server restarts
- **THEN** the message is absent, and a file-backed stream's message published the same way is present

### Requirement: Settlement follows the decision

A message consumed through the delivery helpers SHALL be acknowledged, negatively acknowledged, or terminated only
after the delivery work returned its decision; a panic in the work SHALL be settled as the result reports and SHALL
not acknowledge the message; a work item that outlasts the acknowledgement wait SHALL be kept from redelivery by the
heartbeat policy while the work runs, and SHALL be redelivered when the heartbeat stops.

#### Scenario: Long work with heartbeat

- **WHEN** the work runs past the consumer's acknowledgement wait with a healthy heartbeat
- **THEN** the message is not redelivered to a second handler while the first runs

#### Scenario: Stopped heartbeat

- **WHEN** the heartbeat stops while the work runs past the acknowledgement wait
- **THEN** the server redelivers the message

#### Scenario: Semantic retry

- **WHEN** the work returns a retry decision
- **THEN** the server redelivers the message durably and the delivery count increases

#### Scenario: Work panics

- **WHEN** the work panics
- **THEN** the result's decision is quarantine with the panic as its cause, the message is not acknowledged, and the
  result reports that the owner must stop

### Requirement: Close and Drain are bounded by the caller's context

`Subscription.Drain(ctx)` SHALL refuse a nil context (kept from the pin). `Client.Close(ctx)` and `Client.Connect(ctx)`
SHALL refuse a nil context without touching the connection (changed behaviour: at the pin `Close(nil)` panics on a
connected client, and `Connect(nil)` dials, then panics, leaking the dialled connection; design P13). The bound Close
puts on its drain is stated in "Close bounds its drain by the caller's context" and "Close ends a connection the server
is not reading".

#### Scenario: Nil Close context

- **WHEN** Close is called with a nil context on a connected client
- **THEN** Close returns an error naming the nil context, the connection stays open, and no drain is attempted

#### Scenario: Nil Connect context

- **WHEN** Connect is called with a nil context
- **THEN** Connect returns an error naming the nil context and no dial is attempted

#### Scenario: Nil Drain context

- **WHEN** Drain is called with a nil context
- **THEN** Drain returns an error naming the nil context and makes no server call

### Requirement: Close bounds its drain by the caller's context

`Close` SHALL bound its drain by the caller's context deadline and return within it, reporting the drain outcome, and a
later `Close` SHALL make no server call, and SHALL return nil once the first `Close`'s cleanup and the join are
complete; none of these SHALL be repeated or retried by the client on the caller's behalf.

#### Scenario: Close under an ended context

- **WHEN** Close is called with a deadline shorter than the drain needs
- **THEN** Close returns within the deadline, the connection is closed, and a second Close with a live context returns
  nil once no handler of the client is still running (see "A nil Close means every handler returned")

### Requirement: Close ends a connection the server is not reading

When the context ends before the drain has finished, `Close` SHALL close the socket of a connection this client dialled
and end any dial nats.go has in progress to reconnect it. That ends at once a write the server is not reading, and
closes the connection; the drain is cut short.

#### Scenario: Close while the server is not reading

- **GIVEN** a connection the client dialled, whose server has stopped reading, with a publish held in the write
- **WHEN** Close is called with a 50 ms deadline
- **THEN** Close returns the context's error within the deadline, the connection is closed, and the held publish
  returns an error

#### Scenario: Close while a reconnect is dialling

- **GIVEN** a client whose connection the server dropped, while nats.go dials a reconnect that is not answered
- **WHEN** Close is called with a 50 ms deadline
- **THEN** Close returns the context's error within the deadline

### Requirement: Close refuses new work

Once `Close` has begun, `Connect`, `Subscribe`, `SubscribeForRequests` and the three Consume methods SHALL return
`nats.ErrConnectionClosed`, decided by Close having begun, not by `Status()`. `Connect` SHALL refuse before it
dials. A consumer setup admitted before Close began SHALL keep its claim until its handler invocations have
returned.

#### Scenario: Connect after Close

- **WHEN** Connect is called after Close has begun
- **THEN** it returns ErrConnectionClosed, no dial is attempted, and Status is unchanged

#### Scenario: Subscribe during the drain

- **WHEN** Subscribe or a Consume method is called while Close is draining
- **THEN** it returns ErrConnectionClosed and no handler of it ever runs

#### Scenario: A consumer refused during Close keeps its claim

- **WHEN** a consumer setup admitted before Close began has started native delivery
- **THEN** it returns ErrConnectionClosed with no handle only after its handler invocations returned, or, if its
  setup context ends first, that context's error at that point; either way its claim is held, and Close does not
  return nil, until the handlers have returned

### Requirement: Only Close changes the status once Close begins

While a connection is installed and Close has not begun, a Connect that does not install its own connection SHALL NOT
change `Status()`. Once Close has begun, no writer but Close SHALL change `Status()`. It keeps its value through the
drain and is `Disconnected` for good once Close's cleanup has finished.

#### Scenario: Only Close changes the status once Close begins

- **WHEN** Close has begun and a connection handler or a Connect would change the status
- **THEN** Status keeps the value it had when Close began until Close's cleanup has finished, and reports
  Disconnected from then on

#### Scenario: A losing Connect leaves the winner's status

- **WHEN** two Connect calls overlap, one installs its connection and the other fails or is cancelled
- **THEN** Status is that of the installed connection

### Requirement: A delivery after the recorded end is refused, and counted

A delivery that nats.go hands over after the client has recorded its subscription's or consumer's end SHALL NOT run the
caller's handler. Each refusal SHALL be logged at warn level and counted as `late_delivery_refused` on the JetStream
error metric when the client has JetStream metrics configured.

#### Scenario: Late delivery on an acknowledged consumer

- **WHEN** a delivery reaches the client after it recorded the consumer's end
- **THEN** the handler does not run, the message is not settled, a warn record names the subject and ack policy,
  and the `late_delivery_refused` count rises by one

### Requirement: A late delivery is redelivered or lost by its ack policy

With acknowledgements, a delivery refused as late is redelivered. With `AckPolicy: "none"`, or on a core subscription,
it is lost; the owner accepted this loss (#9 comment 5980769459). A graceful drain SHALL NOT refuse a delivery this way.

#### Scenario: Late delivery without acknowledgements

- **WHEN** a delivery reaches the client after it recorded the end of a consumer with `AckPolicy: "none"`, or of a core
  subscription
- **THEN** the handler does not run and the message is lost

#### Scenario: Graceful drain

- **WHEN** deliveries are still arriving while the client drains gracefully
- **THEN** none of them is refused as a late delivery

### Requirement: A message handler's panic is recovered

A panic in a message handler passed to a Consume method SHALL be recovered by the client, which SHALL Nak the
message, log the panic at error level with the message's subject, and count it as `handler_panic` on the JetStream
error metric when the client has JetStream metrics configured (owner ruling 3, #9 comment 5985697767: only a root
process lets a panic end it). A Nak that fails SHALL be logged with the panic, not discarded.

#### Scenario: A handler panics

- **WHEN** a consumer's message handler panics
- **THEN** the panic does not escape, the message is Nak'd, an error record names the panic and the subject, and
  the `handler_panic` count rises by one

#### Scenario: The Nak after a panic fails

- **WHEN** a handler panics and the Nak that follows returns an error
- **THEN** the error record names the panic, the subject and the Nak error

### Requirement: A setup context does not parent its handlers

`ConsumeStreamWithConfig`, `ConsumeInternalStreamWithConfig`, `Subscribe` and `SubscribeForRequests` SHALL use their
context for setup only and SHALL NOT retain it; a write the server is not reading holds the setup as "A write the server
is not reading holds the connection" states.

#### Scenario: A handler after the setup deadline

- **GIVEN** a consumer, or a `Subscribe` or `SubscribeForRequests` subscription, started with a setup context that then
  ends
- **WHEN** a message or request is delivered after that
- **THEN** its handler receives a context that has not ended

### Requirement: A handler's context descends from one the client owns

Each handler's context SHALL descend from a context the client owns for that consumer or subscription, which the client
SHALL cancel after `Close` has begun, also when the consumer's or subscription's delivery has already ended while a
handler still runs; `Close` SHALL still join every handler invocation (owner ruling, #9 comment 5994720412 item 2).
`ConsumeStreamWithConfigContexts` keeps the caller's `handlerCtx` as the handlers' parent.

#### Scenario: Close begins while a handler runs

- **GIVEN** a consumer, or a `Subscribe` or `SubscribeForRequests` subscription, whose handler is running
- **WHEN** `Close` begins
- **THEN** the handler's context ends, and `Close` returns nil only after the handler has returned

#### Scenario: Close begins after the subscription ended while a handler runs

- **GIVEN** a `Subscribe` or `SubscribeForRequests` subscription unsubscribed while its handler still runs
- **WHEN** `Close` begins
- **THEN** the handler's context ends, and `Close` returns nil only after the handler has returned

### Requirement: A subscription handler's context carries the message's trace

A `Subscribe` or `SubscribeForRequests` handler's context SHALL carry the trace from the message's headers when it has
one and no value of the call's context.

#### Scenario: A handler carries no value of the setup context

- **GIVEN** a `Subscribe` subscription made with a setup context that carries a trace
- **WHEN** a message without trace headers is delivered, and then one with trace headers
- **THEN** the first handler's context carries no trace, and the second carries the trace from its headers

### Requirement: An exported call refuses a nil context before it acts

Every exported `natsclient` call that takes a context and returns an error SHALL refuse a nil context with an
invalid-data error before it touches client state, calls a callback or calls NATS (changed behaviour: at the pin
`Request`, `RequestWithHeaders`, `OpenFrameworkBucket` and their siblings panicked; PR #48, Codex F32).

#### Scenario: Nil context on a request or bucket call

- **WHEN** `RequestClassified`, `RequestWithHeaders`, `OpenFrameworkBucket` or any other exported context-taking,
  error-returning call is given a nil context on a connected client
- **THEN** it returns an invalid-data error, no handler runs and no bucket changes

### Requirement: A retrying request refuses what it cannot attempt

`RequestWithRetryClassified` SHALL take a `retry.Config` and make its attempts as `retry.Do` does: `MaxAttempts` counts
every attempt, and a count below one makes one attempt (a negative count is no longer refused). Changed:
`natsclient.RetryConfig`, whose `MaxRetries` counted the attempts after the first and was refused below zero, is
removed, #222; at the pin a negative count returned success with no reply, Codex F31.

#### Scenario: Negative retry count

- **WHEN** `RequestWithRetryClassified` is called with `MaxAttempts` 0 or -1 and a responder that answers
- **THEN** the responder's handler runs once and the call returns its reply

### Requirement: A retrying request returns a config retry.Do refuses before sending

A config `retry.Do` refuses SHALL be returned by `RequestWithRetryClassified` before anything is sent.

#### Scenario: A config retry.Do refuses

- **WHEN** `RequestWithRetryClassified` is called with a negative `InitialDelay`
- **THEN** it returns an error, whose class is not promised, and the responder's handler never runs

### Requirement: Only an attempt without a reply is retried

Only an attempt that received no reply SHALL be retried; a reply, an error reply included, ends the call.

#### Scenario: An error reply is not retried

- **WHEN** the responder's handler returns an error and `MaxAttempts` is 3
- **THEN** the handler runs once and the call returns the classified error

### Requirement: A retrying request checks its context before every attempt

`RequestWithRetryClassified` SHALL check the context before every attempt, the first included, and SHALL return a
caller's cancellation as an error that matches `context.Canceled` and that `errs.IsTransient` reports transient (Codex
F32).

#### Scenario: Ended context

- **WHEN** a retrying request is called with a context that has already ended
- **THEN** it returns an error matching `context.Canceled` and the responder's handler never runs

### Requirement: A cancellation while an attempt waits for its reply

`RequestWithHeaders`, `RequestClassified` and the retrying call SHALL return a cancellation that arrives while an
attempt waits for its reply as an error that matches `context.Canceled` (early check E1).

#### Scenario: Cancelled while an attempt is in flight

- **WHEN** a caller cancels `RequestWithHeaders`, `RequestClassified` or `RequestWithRetryClassified` while the
  responder holds the request
- **THEN** the call returns an error matching `context.Canceled`

### Requirement: Subscribe returns after the server has read the SUB

SUB and UNSUB are the NATS protocol lines that add and remove a subscription; the server answers a PING with a PONG once
it has read every line sent before it on that connection. `Subscribe` and `SubscribeForRequests` SHALL return a
subscription only after the NATS server has read its SUB (changed behaviour, #144).

#### Scenario: A request from another connection right after the call

- **WHEN** `SubscribeForRequests`, or `Subscribe` with a handler that replies, returns without error on a subject the
  server permits the client to subscribe to, and another connection to the same server sends a request on the subject
  at once
- **THEN** the handler answers it, and the request never fails with "no responders"

This requirement does not say when a responder in another component has subscribed, nor what holds after a reconnect or
across servers in a cluster.

### Requirement: Subscribe sends a PING and waits for the PONG

After subscribing, the client SHALL send a PING on the connection the subscription was made on and wait for the PONG
(one round trip), so a message or request sent from any connection to that server after the call returns finds the
subscription, unless the server refused the SUB. Changed behaviour: at the pin both calls returned while the SUB could
still be in the client's write buffer (`natsclient/client.go:834-849` and `request.go:359` at the pin).

#### Scenario: A PING follows the SUB

- **WHEN** `Subscribe` is called on a connected client
- **THEN** the client sends a PING on the same connection after the SUB, and the call returns after the PONG

### Requirement: The wait for the PONG is bounded

The wait for the PONG SHALL end when the server answers, when the call's context ends, or when `DefaultRequestTimeout`
has passed, whichever comes first. A call whose context has already ended SHALL send no SUB and SHALL return a transient
error matching the context's error.

#### Scenario: The server does not answer

- **WHEN** `Subscribe` is called with a context that has no deadline and the server reads every line but never
  answers the PING
- **THEN** the call returns once `DefaultRequestTimeout` has passed, with no subscription and a transient error
  matching `context.DeadlineExceeded`, and the server then reads an UNSUB for the subscription

#### Scenario: The caller's context ends during the round trip

- **WHEN** the call's context is cancelled while the round trip waits for a server that reads every line but has not
  answered
- **THEN** the call returns at once with no subscription and a transient error matching `context.Canceled`, and the
  server then reads an UNSUB for the subscription

#### Scenario: An ended context

- **WHEN** `Subscribe` is called on a connected client with a context that has already ended
- **THEN** it returns a transient error matching the context's error, and the server reads no SUB

### Requirement: Only the PONG wait of Subscribe is bounded by the call's context

The call's context and `DefaultRequestTimeout` SHALL bound the wait for the PONG only. Each step of the call that takes
nats.go's connection lock (checking the connection, writing the SUB and the PING, and, on a call that fails, clearing
the pending PONG and writing the UNSUB) first waits for any write in progress on that connection.

#### Scenario: Steps behind a write in progress

- **WHEN** another goroutine's write on the connection is in progress when the call needs the connection lock
- **THEN** the call's step waits for that write, whatever the call's context

#### Scenario: A call behind a held write

- **WHEN** the server is not reading, the send buffer is full and a write is held on the connection
- **THEN** the call is held until that write completes or nats.go's write timeout ends it

While the server is not reading and the connection's send buffer is full, a write on that connection, the call's own SUB
or PING or another goroutine's, is held, and so is the call, until that write completes or nats.go's write timeout (one
minute by default) ends it; a call behind more than one held write waits for each in turn. This requirement does not
bound those waits; "A write the server is not reading holds the connection" states them for every call the client makes.

### Requirement: A failed Subscribe ends its subscription

When the call returns no subscription after subscribing (the round trip did not complete, or Close had begun), it SHALL
first end the subscription: it unsubscribes it, so the subscription leaves the client's set of subscriptions and is not
restored on a reconnect, and on a connected client its UNSUB is queued to the server, which drops the subscription when
it reads that line; on a connection Close is draining or has closed, Close's drain or the close ends it instead.

#### Scenario: The subscription is unsubscribed

- **WHEN** the call returns no subscription on a connected client
- **THEN** the subscription is not among those the client restores on a reconnect, and the server reads its UNSUB

### Requirement: A failed Subscribe does not wait for a running handler

The call SHALL NOT wait for a handler invocation of the subscription that is still running; Close joins that invocation
as it joins every other. This differs from a consumer setup refused during Close ("A consumer refused during Close keeps
its claim"), which waits for its handlers.

#### Scenario: A handler is running when the call fails

- **WHEN** a message reaches the subscription's handler while the round trip waits, the handler is still running, and
  `DefaultRequestTimeout` passes
- **THEN** the call returns a transient error matching `context.DeadlineExceeded` while the handler still runs, and a
  Close with a live context returns nil only after that handler returned

### Requirement: Close's join covers every subscription of a failed Subscribe

Close's join SHALL cover every subscription of a failed setup, because a core subscription holds no claim and the
handlers of both `Subscribe` and `SubscribeForRequests` run under a context the client owns ("A handler's context
descends from one the client owns").

#### Scenario: Close joins the handler of a failed setup

- **WHEN** a call returned no subscription while a handler of that subscription still runs, and Close is called with a
  live context
- **THEN** Close returns nil only after that handler has returned

### Requirement: Subscribe returns ErrConnectionClosed once Close has begun

The error SHALL be decided in this order. If Close has begun when the call fails, the call SHALL return
`nats.ErrConnectionClosed`, whatever the round trip's outcome and whether or not the call's context has ended, decided
by Close having begun and not by `Status()`.

#### Scenario: Close begins during the round trip

- **WHEN** a message reaches the subscription's handler while the round trip waits, the handler is still running,
  Close begins, and the server then answers
- **THEN** the call returns an error matching `nats.ErrConnectionClosed` and no subscription while the handler still
  runs, and Close returns nil only after that handler returned

#### Scenario: Close ends the connection during the round trip

- **WHEN** Close begins while the round trip waits, the server never answers, and Close closes the connection when its
  context ends
- **THEN** the call returns an error matching `nats.ErrConnectionClosed` and not `ErrNotConnected`

### Requirement: Subscribe's error when Close has not begun

Otherwise the error SHALL be transient and match `context.Canceled` or `context.DeadlineExceeded` when the context ended
or the bound passed, and SHALL be transient and match `ErrNotConnected`, not `nats.ErrConnectionClosed`, when the
connection was lost or closed by anything other than this client's Close.

#### Scenario: The connection is lost during the round trip

- **WHEN** the connection drops while the round trip waits for the server
- **THEN** the call returns a transient error that matches `ErrNotConnected` and does not match
  `nats.ErrConnectionClosed`, and the subscription is not among those the client restores when it reconnects

### Requirement: Subscribe does not promise to report a refused SUB

The call SHALL NOT be relied on to report a SUB the server refused, for permissions or for the connection's limit on
subscriptions; with nats.go v1.55.0 the call returns the subscription and nil.

#### Scenario: A refused SUB

- **WHEN** the server refuses the SUB for permissions or for the connection's limit on subscriptions
- **THEN** with nats.go v1.55.0 the call returns the subscription and nil

### Requirement: Connect is bounded by its context

`Client.Connect(ctx)` SHALL return a transient error matching the context's error, without dialling, when the context
has already ended, unless Close has begun (Close refuses new work).

#### Scenario: An ended context

- **WHEN** Connect is called with a context that has already ended
- **THEN** Connect returns an error matching the context's error, and the server sees no connection

### Requirement: A pending Connect ends with its context

While Connect dials and while the server's answer to the connection is pending, the context's deadline and its
cancellation SHALL end the attempt: Connect ends the dial or closes the socket it dialled, and returns a transient error
matching the context's error. The context SHALL NOT bound the connection's later reconnects.

#### Scenario: A server that does not answer

- **GIVEN** a server address that accepts the connection and never answers
- **WHEN** Connect is called with a 100 ms deadline
- **THEN** Connect returns an error matching `context.DeadlineExceeded` within the deadline

#### Scenario: A reconnect after Connect's context has ended

- **GIVEN** a client connected with a context that has since ended
- **WHEN** the server drops the connection
- **THEN** the client reconnects, and a request answered by a responder succeeds

### Requirement: A write the server is not reading holds the connection

The client SHALL NOT bound the wait of a call held behind a write the server is not reading (ADR-112).

#### Scenario: A held write holds every call that needs the lock

- **WHEN** the server is not reading, the send buffer is full and a write is held
- **THEN** a call that needs the connection lock, such as Publish or Subscribe, waits for that write whatever its
  context

nats.go takes one lock for every write on a connection. While the server is not reading and the connection's send buffer
is full, a write holds that lock until it completes or nats.go's write timeout (one minute by default,
`WithWriteTimeout`) ends it, and every call that needs the lock waits, whatever its context: `Publish`,
`RequestWithHeaders` (and the classified calls through it), `Subscribe`, the JetStream and key-value calls, and a
consumer's setup. A call behind more than one held write waits for each in turn.

When the write timeout ends a write that was partly sent, nats.go v1.55.0 closes the socket and reconnects (PR #492
comments 6545759092, the probes, and 6545866336, the owner's ruling). The client does not promise how soon the
connection carries messages again. nats.go's stale-connection check, which sends a PING every 30 s by default
(`WithPingInterval`) and declares the connection stale at the third PING with no answer, finds a silent server when no
write is held; it does not fire while a write is held.

### Requirement: A held call does not hold Close or Connect

`Close` is the exception: on a connection the client dialled it closes the socket when its context ends ("Close ends a
connection the server is not reading"), and every held call then returns an error. The client SHALL NOT hold its own
lock while it calls into nats.go, so a call held this way does not hold `Close` or `Connect`.

#### Scenario: A held call does not hold Close

- **GIVEN** a `Subscribe` held behind a write the server is not reading
- **WHEN** Close is called with a 50 ms deadline
- **THEN** Close returns the context's error within the deadline, and the `Subscribe` returns an error matching
  `nats.ErrConnectionClosed`

### Requirement: The write timeout and the PING interval are settable

`WithWriteTimeout(d)` SHALL set nats.go's write timeout, and `WithPingInterval(d)` SHALL set the interval of nats.go's
PINGs, for every connection the client dials. `NewClient` SHALL refuse either option with a value that is not
positive, returning an invalid-class error. Without them, the client SHALL use nats.go's one-minute write timeout and
a 30 s PING interval.

#### Scenario: A held write ends at the write timeout

- **GIVEN** a client with `WithWriteTimeout(300 * time.Millisecond)` and `WithPingInterval(300 * time.Millisecond)`,
  whose server has stopped reading, with a publish held in the write
- **WHEN** 300 ms pass
- **THEN** the held publish returns an error, and once the server reads again the client reconnects and a request
  answered by a responder succeeds

#### Scenario: A value that is not positive

- **WHEN** `NewClient` is called with `WithWriteTimeout(0)` or `WithPingInterval(-time.Second)`
- **THEN** it returns an error for which `errs.IsInvalid` reports true, and no client

### Requirement: Close returns nil only after everything the client owns has finished

`Client.Close` SHALL return nil only after every piece of work the client owns has finished: its background work, every
running invocation of a message handler passed to `Subscribe`, `SubscribeForRequests` or a Consume method, the event
handlers of the connection it closes when this client dialled it, and its async publish error handler as far as nats.go
lets the client observe it (D3 declares the one residual).

#### Scenario: A nil Close means every handler returned

- **WHEN** a message handler passed to Subscribe or a Consume method is running and Close is called, first with an
  ended context and then with a live one
- **THEN** the first Close returns the context's error, and the second returns nil only after the handler returned

### Requirement: Close reports a drain that runs out of time

The join SHALL hold on every Close path, a drain that runs out of time included, which Close SHALL report as a transient
error wrapping `nats.ErrDrainTimeout` whichever timer ran out first.

#### Scenario: A drain that runs out of time is reported

- **WHEN** a message handler is still running when the drain timeout passes, and Close's context is live
- **THEN** the first Close returns an error wrapping the drain timeout, after the handler has returned

### Requirement: Each Close returns within its own context

Each Close SHALL return within its own context and SHALL NOT wait on another caller's drain.

#### Scenario: Each Close observes its own context

- **WHEN** one Close is draining and a second Close is called with an ended context
- **THEN** the second Close returns the context's error without waiting for the drain

### Requirement: Close from inside a client callback returns an error

A Close called from inside one of the client's callbacks SHALL return its context's error and never nil.

#### Scenario: Close from inside a client callback

- **WHEN** a client callback calls Close with a bounded context
- **THEN** Close returns that context's error and never nil

### Requirement: A retried update passes the revision it read

The callback of `natsclient.KVStore.UpdateWithRetryRead` SHALL get the stored bytes and the revision read, 0 for an
absent key. A callback error matching `ErrKVSkipWrite` SHALL make that run write nothing, and the call SHALL return 0
and no error. The returned revision SHALL be the call's own commit, or 0.

#### Scenario: A skip writes nothing

- **WHEN** a key is at revision R and the update callback returns a value with an error wrapping `ErrKVSkipWrite`
- **THEN** the call returns 0 and no error after one run, and the key keeps its value at revision R

#### Scenario: A conflict passes the newer revision

- **WHEN** the callback's first run reads revision R, and the key is written at revision E before that run's value
  commits
- **THEN** the second run gets the bytes written at E and the revision E

### Requirement: An unconfirmed write ends a retried update

`natsclient.KVStore.UpdateWithRetryRead` SHALL run its callback again only after the bucket refused the previous run's
write as a revision conflict, after the write returned `jetstream.ErrNoStreamResponse`, or after its read failed. Any
other error from the create or the update SHALL end the call with that error and revision 0. `UpdateWithRetryRev`,
`UpdateWithRetry` and `UpdateJSON` SHALL behave the same.

#### Scenario: A write that stood but returned an error

- **WHEN** the callback returns a value, the bucket stores it, and the write returns an error that is neither a
  conflict nor `ErrNoStreamResponse`
- **THEN** the call returns that error (`errors.Is`) and revision 0 after one run, and the key holds the value written

#### Scenario: A write no stream answered is retried

- **WHEN** the first run's write returns `ErrNoStreamResponse` and the second run's write is stored
- **THEN** the call returns that write's revision and no error, and the key was written once

### Requirement: An unclassified handler error is sent as fatal

When a `SubscribeForRequests` handler returns an unclassified error (no `*errs.ClassifiedError` in its chain and none of
the sentinels `errs.IsTransient`, `errs.IsFatal` or `errs.IsInvalid` list), the reply SHALL carry
`X-Error-Class: fatal`. A `RequestClassified` caller SHALL receive an error for which `errs.IsFatal` reports true and
`errs.IsTransient` reports false.

#### Scenario: A plain handler error

- **WHEN** a handler returns `errors.New("marshal failed")`
- **THEN** the reply's `X-Error-Class` is `fatal`, and the requester's error reports `errs.IsFatal` true and
  `errs.IsTransient` false

### Requirement: A handler error never arrives as reply data

`RequestClassified` and `RequestWithRetryClassified` SHALL return a reply that carries `X-Status: error` as an error
and no data: a `*errs.ClassifiedError` with the reply's class, code, message and detail.

#### Scenario: A classified call gets the handler's error

- **WHEN** a `SubscribeForRequests` handler returns an error with class invalid and a code, and the caller uses
  `RequestClassified`
- **THEN** the call returns no data and an error for which `errs.IsInvalid` reports true and whose `Code` is the
  handler's code

### Requirement: The raw request call returns an error reply as received

`RequestWithHeaders` SHALL return the reply message as received, headers included, with a nil error, and `ClassifyReply`
on that message SHALL return the same classified error.

#### Scenario: The raw call keeps the headers

- **WHEN** the same handler is called with `RequestWithHeaders`
- **THEN** the call returns a nil error and a message whose `X-Status` header is `error`, and `ClassifyReply` on it
  returns the classified error

### Requirement: No other call returns a reply

No other natsclient call SHALL send a request and return its reply (changed: at the pin `Request` and `RequestWithRetry`
returned an error reply's body as data with a nil error; both are removed, #222).

#### Scenario: Request and RequestWithRetry are gone

- **WHEN** the natsclient package is searched for `Request` and `RequestWithRetry`
- **THEN** neither exists

### Requirement: A failed call refuses no other call

No natsclient call SHALL refuse because other calls failed. A call that fails SHALL return its own error and SHALL leave
`Status()` as `Connect`, the connection's events and `Close` set it; no periodic check of its own sets it.

#### Scenario: Failures on one subject leave other calls working

- **WHEN** a connected client makes twenty `PublishToStream` calls to a subject no stream captures, and each fails
- **THEN** each error is that publish's own failure, a `PublishToStream` to a subject a stream captures then
  succeeds, and `Status()` reports `Connected`

### Requirement: There is no circuit breaker

Changed: at the pin, fifteen failed calls or dials with no success between them opened a circuit breaker; until its
backoff ended, JetStream and request calls returned `ErrCircuitOpen`, as did `Connect` while no connection was
installed, and the status then read `Disconnected` on a live connection until the health monitor's next tick. The
breaker is removed (#222), and natsclient SHALL NOT refuse a call for it.

#### Scenario: Many failures in a row

- **WHEN** fifteen or more calls fail with no success between them
- **THEN** a later call does not return `ErrCircuitOpen`, and `Status()` is not changed by the failures

### Requirement: The not-connected refusal carries the transient class

`ErrNotConnected` SHALL be transient by `errs.IsTransient` and by `errs.Classify`.

#### Scenario: Not connected

- **WHEN** a call returns `ErrNotConnected`
- **THEN** `errs.IsTransient` reports true and `errs.Classify` returns `ErrorTransient`

### Requirement: A refusal the server reports is counted

When the client was built with `WithMetrics`, it SHALL register a counter `semengine_nats_server_refusals_total` with
label `reason` on that registry through `metric.RegisterOrGet`. A client built without metrics SHALL write the log line
only.

#### Scenario: Metrics on and off

- **WHEN** a client is built with `WithMetrics`, and another without
- **THEN** the first registers `semengine_nats_server_refusals_total` with label `reason` on its registry, and the
  second writes the log line only

### Requirement: Each refusal the server reports adds one to the count

Each refusal nats.go reports to the client's async error handler as `nats.ErrPermissionViolation` SHALL add one to the
counter with reason `permission_violation`. Each reported as `nats.ErrMaxSubscriptionsExceeded` SHALL add one with
reason `max_subscriptions_exceeded`. A refusal SHALL be decided with `errors.Is`, never by the error's text, so a
refused publish and a refused SUB count alike.

#### Scenario: A subscription over the server's limit is counted

- **WHEN** a client with metrics subscribes and the server answers the SUB with "maximum subscriptions exceeded"
- **THEN** the call returns the subscription and nil, and the `max_subscriptions_exceeded` count rises by one

#### Scenario: A refused publish is counted the same way

- **WHEN** the server answers a publish from a client with metrics with a permissions violation
- **THEN** the `permission_violation` count rises by one

This requirement does not say how soon after the call returns the counter rises.

### Requirement: The count is made before the log line

The count SHALL be made before the client's `NATS error` log line for that refusal is written.

#### Scenario: A refused subscription is counted

- **WHEN** a client with metrics subscribes and the server answers the SUB with a permissions violation before the
  PONG
- **THEN** the call returns the subscription and nil, and when the refusal's `NATS error` record is written the
  `permission_violation` count has already risen by one

### Requirement: Subscribe still returns the subscription for a refused SUB

`Subscribe` and `SubscribeForRequests` SHALL still return the subscription and nil for a SUB the server refused (owner
ruling on #169, 2026-10-12; changed: before this change a refusal was only logged).

#### Scenario: A refused SUB returns the subscription

- **WHEN** a client subscribes and the server refuses the SUB
- **THEN** the call returns the subscription and nil

### Requirement: The key listings complete the same way

`KVStore.KeysByFilter`, `natsclient.FilteredKeys`, and `KVStore.Keys` with the filter `>` SHALL list keys through one
implementation over the reader's `WatchFiltered`. They SHALL return every key in the watcher's initial snapshot, and
nil with no error when it holds none. `KVStore.Keys` SHALL return its keys sorted, each once. Changed: `KVStore.Keys`
read through nats.go's `Keys`, which returned the keys gathered so far when its watch closed early (#533).

#### Scenario: No key matches

- **WHEN** no key in a bucket on a NATS server matches the filter, or `KVStore.Keys` lists an empty bucket
- **THEN** the call returns nil and no error

#### Scenario: A repeated key is listed once

- **WHEN** the watcher's initial snapshot delivers a key more than once, out of key order
- **THEN** `KVStore.Keys` returns each key once, in sorted order

### Requirement: A filtered listing cut short returns no keys

When the context ends, or the watcher's update channel closes before the snapshot is complete, they SHALL return no keys
and an error, matching the context's error when it ended.

#### Scenario: Cancelled during the snapshot

- **WHEN** a listing's context is cancelled after the first key arrives and before the snapshot completes
- **THEN** the call returns no keys and an error matching `context.Canceled`, and the watcher's update channel has
  closed

#### Scenario: The watcher closes before the snapshot completes

- **WHEN** the watcher's update channel closes before the end-of-snapshot marker, with the context live
- **THEN** the call returns no keys and an error

### Requirement: A filtered listing stops its watcher before returning

Before returning, they SHALL stop the watcher and wait at most 5 s, past the call's context, for its update channel to
close. Once the snapshot is complete and the channel has closed, an error from Stop SHALL NOT fail the listing, as
nats.go `Keys` ignores it. Changed: such an error failed the listing (owner, 2026-11-07, #533).

#### Scenario: The watcher is stopped

- **WHEN** a listing returns
- **THEN** the watcher is stopped, and the call waited at most 5 s, past its context, for the update channel to close

#### Scenario: Stop fails after a complete snapshot

- **WHEN** the snapshot completes, Stop returns an error such as a denied consumer delete, and the channel closes
- **THEN** the listing returns its keys and no error

### Requirement: The key listings differ in their time bound

`KeysByFilter` and `Keys` SHALL also apply the store's operation timeout; `FilteredKeys` SHALL be bounded by its
caller's context. Changed: `FilteredKeys` read through nats.go's `ListKeysFiltered`, took a reader offering that
method, and returned the keys gathered so far when the lister's channel closed with the context live (#222).

#### Scenario: The bound of each call

- **WHEN** the listing does not complete in time
- **THEN** `KeysByFilter` and `Keys` end at the store's operation timeout or their caller's context, and
  `FilteredKeys` ends only with its caller's context

### Requirement: A caller can wait for one consumer's handlers

`Client.WaitConsumerHandlers(ctx, handle)` SHALL return nil once delivery on that consumer has ended, every handler
invocation of it has returned and its durable claim is released, and SHALL NOT stop delivery itself. If `ctx` ends first
it SHALL return an error matching `ctx.Err()` and change nothing. It SHALL refuse a nil `ctx`, and a handle this client
did not return, as invalid input without waiting or panicking. It SHALL never close the client.

#### Scenario: A handler still runs after the consumer's end

- **WHEN** a handler is held mid-invocation and the consumer's handle is stopped, or the broker is gone for good
- **THEN** the wait returns only after the handler returns, then nil, and a consumer with the same durable can start
- **AND** the tests that verify this are `TestWaitConsumerHandlersWaitsForRunningHandler` and
  `TestWaitConsumerHandlersAfterConnectionLoss`

#### Scenario: The context ends first

- **WHEN** the context ends while a handler still runs
- **THEN** the call returns an error matching the context's error, a message published after it is still delivered
  to the handler, and once the handle is stopped a call with a fresh context returns nil
- **AND** the test that verifies this is `TestWaitConsumerHandlersContextEndsFirst`

#### Scenario: A handle the client did not return

- **WHEN** the handle is nil, another client's, or a value nats.go never made, a non-comparable one included
- **THEN** the call returns an invalid-input error at once
- **AND** the test that verifies this is `TestWaitConsumerHandlersRefusesUnknownHandle`

#### Scenario: A nil context

- **WHEN** the call is given a nil context
- **THEN** it returns an invalid-input error at once
- **AND** the test that verifies this is `TestWaitConsumerHandlersRefusesNilContext`

#### Scenario: After Close

- **WHEN** the client's `Close` has returned nil
- **THEN** a call with one of its handles returns nil at once
- **AND** the test that verifies this is `TestWaitConsumerHandlersAfterClose`

### Requirement: Server URLs are logged without their credentials

Every log line in which the client names its servers SHALL show scheme, host and port only. An entry that does not
parse, or whose apparent host could be part of a credential, SHALL be shown as `[unreadable server URL]`. The client
SHALL dial, and `URLs()` SHALL return, the URLs as given.

#### Scenario: A token in the URL

- **WHEN** a client created with `nats://<token>@host:4222` connects
- **THEN** its log lines name `nats://host:4222`, and no log record holds the token

#### Scenario: An ordinary list

- **WHEN** a client is created with `nats://<token>@a:4222,nats://b:4222`
- **THEN** its log line names `nats://a:4222,nats://b:4222`

### Requirement: A list with user info after its first entry is not named

When any entry after the first contains `@`, the log SHALL show one `[unreadable server URL]` for the whole list,
whatever scheme the entry starts with. A valid, fully qualified list with user info after its first entry therefore
loses its names in the log and the cause in a failed `Connect`'s error.

#### Scenario: A list with user info after its first entry

- **WHEN** a client is created with `nats://a:4222,nats://<token>@b:4222`
- **THEN** its log line shows one `[unreadable server URL]` and neither host

#### Scenario: A scheme inside the credential

- **WHEN** a client is created with `nats://user:pa,MARKER,nats://tail@host:4222`
- **THEN** its log line shows one `[unreadable server URL]` and no part of the credential

#### Scenario: A comma in the credential

- **WHEN** a client is created with `nats://user:1234,rest@host:4222`
- **THEN** its log line shows `[unreadable server URL]` and no part of the credential

### Requirement: Connect's error quotes no credential from a server URL

When the log would show any part of the URLs as `[unreadable server URL]`, a `Connect` that cannot establish its
connection SHALL return a fixed message that quotes nothing from the URLs, in place of the cause. The error SHALL stay
transient. An ended context SHALL still be reported as the context's error. When the URLs are all readable, the error
SHALL carry its cause.

#### Scenario: A password that breaks the URL

- **WHEN** Connect is called on a client created with `nats://user:pa/ss@host:4222`
- **THEN** it returns a transient error with the fixed message and no part of the password

#### Scenario: A token whose first part reads as a host

- **WHEN** Connect fails on a client created with `nats://secret.invalid/part@host:4222`
- **THEN** the error holds neither `secret.invalid` nor `part`

#### Scenario: A lookup failure that names part of a token

- **WHEN** Connect is called on a client created with `nats://MARKER.invalid,nats://tail@host:4222` and the lookup of
  `MARKER.invalid` fails
- **THEN** the error is the fixed message and holds neither `MARKER` nor `tail`

#### Scenario: A server that is down

- **WHEN** Connect is called on a client created with `nats://<token>@host:4222` and nothing listens there
- **THEN** the error matches `nats.ErrNoServers`

### Requirement: Consumer setup refuses a policy name it cannot honour

`ConsumeStreamWithConfig`, `ConsumeStreamWithConfigContexts` and `ConsumeInternalStreamWithConfig` SHALL accept a
`StreamConsumerConfig.DeliverPolicy` of `all`, `last`, `last_per_subject`, `new` or empty, and an `AckPolicy` of
`explicit`, `none`, `all` or empty, and SHALL refuse any other value before creating a stream or a consumer, with an
error classed as invalid input that names the field and the value. An empty `DeliverPolicy` SHALL mean `all`, and an
empty `AckPolicy` `explicit`.

#### Scenario: A name the client cannot honour

- **WHEN** a caller passes `DeliverPolicy` `by_start_time` or a misspelled name, or a misspelled `AckPolicy`, with
  `AutoCreate` set, to any of the three entry points
- **THEN** the call returns an invalid-input error naming the field and the value
- **AND** neither the stream nor the consumer exists on the server afterwards
- **AND** the test that verifies this is `TestIntegration_ConsumerSetupRefusesPolicyNames`

#### Scenario: Every accepted name, and none

- **WHEN** a caller passes each accepted name, or none
- **THEN** the consumer is created with that policy, or with `all` and `explicit` for none
- **AND** the test that verifies this is `TestIntegration_ConsumerSetupRefusesPolicyNames`

### Requirement: Stream auto-creation refuses an unknown storage or retention

When `StreamConsumerConfig.AutoCreate` is set, consumer setup SHALL accept a `StreamAutoCreateConfig.Storage` of `file`,
`memory` or empty, and a `Retention` of `limits`, `interest`, `workqueue` or empty, and SHALL refuse any other value,
`work_queue` included, whether or not the stream exists, before creating a stream or a consumer. The error SHALL be
classed as invalid input and SHALL name the field and the value. An empty `Storage` SHALL mean `file`, and an empty
`Retention` `limits`.

#### Scenario: A value the client does not know

- **WHEN** a caller sets `AutoCreate` with a misspelled `Storage`, a misspelled `Retention` or `Retention` `work_queue`,
  for a stream that is absent and for one that exists
- **THEN** the call returns an invalid-input error naming the field and the value
- **AND** no stream and no consumer has been created
- **AND** the test that verifies this is `TestIntegration_AutoCreateRefusesUnknownStreamValues`

#### Scenario: Every accepted value, and none

- **WHEN** a caller sets `AutoCreate` for an absent stream with each accepted value, or none
- **THEN** the stream is created with that storage and retention, or with `file` and `limits` for none
- **AND** the test that verifies this is `TestIntegration_AutoCreateRefusesUnknownStreamValues`

### Requirement: A direct key read returns every live key or an error

`Client.KeysByPrefixDirect` SHALL return the live keys under a prefix of the named bucket on that client's server, read
with one batched direct get, and nil with no error when there is none. Keys that were deleted or purged SHALL be left
out. It SHALL refuse a nil context, and a prefix that is not a valid key filter once `>` is added, before any request.
When rows are missing from the reply, it SHALL return no keys and an error.

#### Scenario: The reply equals the bucket

- **WHEN** keys under several prefixes are put, deleted, purged and put again in a generated order on a real server
- **THEN** each read equals a model of the live keys, an unwritten prefix gives nil, and no other prefix's key is
  present (`TestIntegration_KeysByPrefixDirectMatchesModel`)

#### Scenario: A reply cut short

- **WHEN** a reply stops before its end marker, loses its first or a later row, or ends with rows unsent
- **THEN** the call returns no keys and an error (`TestKeysByPrefixDirectCutShort`)

### Requirement: A declined direct key read lists instead

An initial `404 No Results` SHALL return nil without a listing. On any other error status, including `404 Message Not
Found`, or a no-responder error, `KeysByPrefixDirect` SHALL discard any direct rows, log the reason at debug level and
list the same bucket under the original deadline. Silence until the deadline SHALL fail.

#### Scenario: Two buckets of one name

- **WHEN** two servers each hold a bucket of the same name with different keys under one prefix, few enough to be
  answered directly and then too many, and a client of each server reads it
- **THEN** each client gets its own server's keys, from the direct read and from the listing after a decline
  (`TestIntegration_KeysByPrefixDirectReadsOneBucket`)

#### Scenario: More rows than one reply holds

- **WHEN** a prefix on a real server holds 1,024 rows, 1,025 rows, or 25 rows and the markers of 1,000 deleted ones
- **THEN** each call returns every live key; only the first is answered without a listing
  (`TestIntegration_KeysByPrefixDirectAtServerLimit`)

#### Scenario: A server that does not offer it

- **WHEN** the bucket's stream has direct get switched off, or the server answers `408 Empty Request`, or
  `404 Message Not Found`
- **THEN** the call returns the keys the listing returns (`TestKeysByPrefixDirectListsWhenDeclined`)

### Requirement: The deadline of a direct key read covers receiving the keys

The caller's context and a 5 s limit SHALL bound the direct read and the listing together. When either ends before the
complete set of keys has arrived, the call SHALL return no keys and an error. They do not bound stopping the listing's
watcher afterwards, which "A filtered listing stops its watcher before returning" governs, so the call MAY return its
keys later.

#### Scenario: The account forbids the request

- **WHEN** the client's user may list the bucket and may not publish the direct get subject
- **THEN** the call returns no keys and an error matching `context.DeadlineExceeded`
  (`TestKeysByPrefixDirectForbidden`)

#### Scenario: The context ends between the two reads

- **WHEN** the context ends after a direct read is declined and before the listing begins
- **THEN** the call returns no keys and an error matching the context's
  (`TestKeysByPrefixDirectListsUnderTheSameContext`)

#### Scenario: Stopping the watcher is held

- **WHEN** a listing has its complete snapshot and stopping its watcher does not return
- **THEN** the listing does not return until it does (`TestKVStoreFilteredStopIsSynchronous`)

### Requirement: Each declined direct key read is counted

A client built with `WithMetrics` SHALL register a counter `semengine_nats_direct_read_fallbacks_total` with the one
label `reason`, and SHALL add one each time a direct key read is declined and a listing takes its place: under
`too_many_results` for `413`, `no_responders` when nothing serves the request, and `other` for any other status.

#### Scenario: A decline and a direct answer

- **WHEN** a read is declined for each of those reasons, and others are answered directly or with an initial
  `404 No Results`
- **THEN** each decline adds one under its reason, and the others add nothing
  (`TestKeysByPrefixDirectListsWhenDeclined`, `TestKeysByPrefixDirectLeavesOutMarkers`)

### Requirement: A wait for a bucket ends at its timeout

`WaitForBucket` SHALL look the bucket up at once and then 500 ms after each failed lookup, until it exists, `timeout`
has passed or the caller's context ends. Each lookup's context SHALL end after 5 s, so an unanswered lookup is followed
by another while time remains. A `timeout` of zero or less SHALL be refused with an invalid-class error before any
lookup. A lookup behind a write the server is not reading is held as every other call is, and may outlast those 5 s and
`timeout`.

#### Scenario: The bucket appears during the wait

- **WHEN** another component creates the bucket after the first lookup found nothing
- **THEN** a later lookup finds it and `WaitForBucket` returns it

#### Scenario: Every lookup fails until the timeout

- **WHEN** `WaitForBucket` is called with a timeout of 750 ms on a client that is not connected
- **THEN** it returns an error once 750 ms have passed on its clock

#### Scenario: A timeout that allows no wait

- **WHEN** `WaitForBucket` is called with a timeout of zero or a negative one
- **THEN** it returns an invalid-class error and sends no lookup, whether or not the bucket exists

### Requirement: A failed wait for a bucket says why

The error of a failed `WaitForBucket` SHALL name the bucket and match, with `errors.Is`, `context.DeadlineExceeded` when
the time ran out and `context.Canceled` when the caller cancelled. It SHALL also match the error of the last lookup that
failed for a reason other than the wait's own end, when there was one.

#### Scenario: The bucket never appears

- **WHEN** the timeout passes and the server answered that the bucket does not exist
- **THEN** the error names the bucket and matches `context.DeadlineExceeded` and `jetstream.ErrBucketNotFound`

#### Scenario: The client is not connected

- **WHEN** the caller's context is cancelled while the client is not connected
- **THEN** the error matches `context.Canceled` and `ErrNotConnected`

### Requirement: The heartbeat delivery check refuses an ack policy other than explicit

`ValidateHeartbeatDeliveryPolicy` SHALL accept an ack policy of `explicit` or empty, which means `explicit`, and SHALL
refuse any other value with an error that names it. `ConsumeDeliveryWithHeartbeat` SHALL run no work for the policy
returned with the error. A consumer created from another configuration than the one checked is not detected.
`SettleDelivery` and `SettleDeliveryWithRetry` receive no consumer configuration and check no ack policy.

#### Scenario: A policy that cannot settle each message

- **WHEN** a caller validates a heartbeat delivery whose configuration has the ack policy `all`, `none` or a name the
  client does not know
- **THEN** the call returns an error naming the value
- **AND** the test that verifies this is `TestValidateHeartbeatDeliveryPolicy`

#### Scenario: Explicit, and none given

- **WHEN** the configuration has the ack policy `explicit`, or leaves it empty, and its timing is valid
- **THEN** the call returns a policy
- **AND** the test that verifies this is `TestValidateHeartbeatDeliveryPolicy`

#### Scenario: The policy returned with an error

- **WHEN** a caller passes the zero policy to `ConsumeDeliveryWithHeartbeat`
- **THEN** no work runs, the message is not settled, and the result reports that the owner must stop
- **AND** the test that verifies this is `TestConsumeDeliveryWithHeartbeatPanicAndZeroPolicyFailClosed`

### Requirement: The slow-consumer line names the stream and the consumer

When nats.go reports `nats.ErrSlowConsumer` for a JetStream subscription, the client SHALL ask the server for the
subscription's consumer, only while the connection is up, and its `NATS error` log line SHALL carry the attributes
`stream` and `consumer` beside the ones it carries today.

#### Scenario: A bucket's consumer drops messages

- **WHEN** an ordered consumer on a bucket's stream drops a message because its buffer is full
- **THEN** the line names the bucket's stream, `KV_` and the bucket's name, and the consumer the server lists there
- **AND** the test that verifies this is `TestIntegration_SlowConsumerLineNamesStreamAndConsumer`

### Requirement: The slow-consumer line is written without the names

When the server does not name the consumer, the line SHALL be written with `consumer_available` false and neither name.
For a subscription that is not a JetStream one, the client SHALL ask nothing and the line SHALL carry none of the three.

#### Scenario: The consumer is gone

- **WHEN** the subscription's consumer was deleted before the line is written
- **THEN** the line is written with `consumer_available` false and neither name
- **AND** the test that verifies this is `TestIntegration_SlowConsumerLineWithoutConsumer`

#### Scenario: The consumer is being made again

- **WHEN** a slow-consumer error of an ordered consumer is reported while nats.go makes that consumer again
- **THEN** the line is written with `consumer_available` false and neither name, whether or not the client is connected
- **AND** the test that verifies this is `TestIntegration_SlowConsumerLineDuringOrderedReset`

#### Scenario: A plain subscription

- **WHEN** a subscription that is not a JetStream one drops messages
- **THEN** the line carries `subject` and `dropped` as today, and none of the three
- **AND** the test that verifies this is `TestIntegration_ClientHandleErrorLogsObservedSlowConsumerDropCount`

### Requirement: A key listing names every key that exists throughout

A key listing over a bucket opened through the client SHALL name every matching key that exists from the call's start
until it returns, whatever is written meanwhile, or return no keys and an error. A key created or deleted during the
call MAY be named or not. The promise excludes all mirrors, buckets with more than one replica, and listings whose
watch is interrupted and resumed on a bucket that keeps several versions. A mirror in the same account
is listed as empty without an error.

#### Scenario: A key is overwritten during the listing

- **WHEN** a key that exists throughout is overwritten after the listing starts and before the watcher's
  end-of-snapshot marker, in a bucket that keeps one version or several
- **THEN** the listing names it (`TestIntegration_ListingNamesKeyOverwrittenMeanwhile`)

#### Scenario: Keys are written, deleted and created during the listing

- **WHEN** keys are listed while generated writes, deletes and re-creations run (seed recorded)
- **THEN** every key that existed throughout is named, and no key deleted before the call and not created again is
  (`TestIntegration_ListingMatchesModel`)

#### Scenario: More names than one server reply holds

- **WHEN** a bucket of 150,000 keys is listed while about 1,000 keys a second are created and others are overwritten
- **THEN** the listing names every key that existed throughout (`TestIntegration_ListingPagesNamesWhileKeysAreCreated`)

### Requirement: A resumed listing goes by the newest entry it received

When a listing's watch is interrupted and resumed, the newest entry the listing received of each key SHALL decide
whether it names the key, and the listing SHALL read to the last matching entry that its check found, when it found
one. On a bucket that keeps several versions this corrects old versions that the resumed watch brings back, but not in
every case: such a listing can still leave out a key that exists, or name a deleted one, without an error.

#### Scenario: The connection drops while nobody writes

- **WHEN** a bucket that keeps several versions holds a key that was deleted and written again and one that was written
  and deleted, both before the listing starts, the connection drops and comes back while the listing runs, nothing is
  written meanwhile, and the check finds the last matching entry
- **THEN** a listing that returns keys names the first and not the second
  (`TestIntegration_ListingSurvivesADroppedConnection`, `TestListingTakesTheNewestOfReplayedVersions`)

### Requirement: Names that come in several replies have no gap

When the server's names need more than one reply, each further reply SHALL start at or before the end of the one before
it. When one does not, or holds no name, the listing SHALL return no keys and an error.

#### Scenario: Names are removed and created between two replies

- **WHEN** the watcher did not deliver a key that exists throughout, that key is the first name past the first reply,
  and between the two replies one name before it is removed and one after it is created
- **THEN** the names asked for hold the key, and the listing names it
  (`TestIntegration_ListingNamesHaveNoGapBetweenReplies`)

#### Scenario: More names are removed than the replies overlap

- **WHEN** the same happens with as many names removed and created as the replies overlap
- **THEN** the listing returns no keys and an error (`TestIntegration_ListingNamesHaveNoGapBetweenReplies`)

### Requirement: Every key listing over a client's bucket makes that promise

The promise, with the exceptions it states, SHALL hold for `KVStore.Keys`, `KVStore.KeysByPrefix`,
`KVStore.KeysByFilter`, `natsclient.FilteredKeys` and `Client.KeysByPrefixDirect`. A bucket opened through the client is
one that `Client.CreateKeyValueBucket`, `Client.GetKeyValueBucket` or `kvcatalog.OpenCatalogReader` returned.

#### Scenario: A catalog reader

- **WHEN** `FilteredKeys` lists a reader from `kvcatalog.OpenCatalogReader` while a key is overwritten
- **THEN** it names the key (`TestIntegration_CatalogReaderListingIsChecked`)

### Requirement: A listing that cannot be checked returns no keys

When the server does not answer the check, refuses it for another reason than an exhausted consumer count, or the
caller's context ends before the check does, the listing SHALL return no keys and an error. A key name that the server
gave and the watcher does not deliver, as a value or as a deletion, SHALL fail the listing when its context ends. A
caller whose context has no deadline waits until it is cancelled.

#### Scenario: The check fails

- **WHEN** the watcher's snapshot completes and the server refuses the request that checks it, for another reason than
  an exhausted consumer count
- **THEN** the listing returns no keys and an error (`TestListingCheckFailureReturnsNoKeys`)

#### Scenario: Cancelled in the last part of the check

- **WHEN** the caller's context is cancelled during the check, and the check still succeeds
- **THEN** the listing returns no keys and the context's error (`TestListingCancelledDuringItsCheckReturnsNoKeys`)

#### Scenario: A name that never arrives

- **WHEN** the server names a key that the watcher did not deliver, and the listing's time ends without its entry
- **THEN** the listing returns no keys and an error (`TestListingFailsOnANameThatNeverArrives`)

#### Scenario: Cancelled while it waits for a name

- **WHEN** a caller whose context has no deadline cancels it while the listing waits for such a name
- **THEN** the listing returns no keys and the context's error (`TestListingCancelledWhileItWaitsForAName`)

### Requirement: The check keeps within the limits that the watch keeps within

The check's consumer SHALL leave its inactivity threshold unset, and the listing SHALL request its deletion as soon as
the server has answered.

#### Scenario: The stream limits how long a consumer may be inactive

- **WHEN** a bucket's stream allows an inactivity threshold of 500 ms at most, and the bucket is listed
- **THEN** the listing names its keys (`TestListingUnderAShortInactiveThresholdIsChecked`)

#### Scenario: No consumer is left for the check

- **WHEN** the stream or the account allows one consumer, which the listing's watcher is, and the bucket is listed, both
  quiet and while a key is overwritten
- **THEN** the listing names every key that exists throughout (`TestListingWithOneConsumerAllowedIsChecked`)

### Requirement: The check needs no new permission and requests no stored value

A checked listing SHALL publish only to the subjects that opening a bucket and watching it with the listing's filter
use: `$JS.API.STREAM.INFO.KV_<bucket>`, consumer creation and deletion, and flow control. No value SHALL be requested or
sent to the listing. The direct read that `Client.KeysByPrefixDirect` tries before it lists is not a listing.

#### Scenario: A user who may only open and watch

- **WHEN** a user who may not publish to `$JS.API.DIRECT.GET.KV_<bucket>.>` or `$JS.API.STREAM.MSG.GET.KV_<bucket>`
  lists a bucket, through each entry point, while a key is overwritten
- **THEN** the listing names every key that exists throughout (`TestListingNeedsNoPermissionToReadEntries`)

#### Scenario: Large values

- **WHEN** a bucket is listed whose values are 900,000 bytes, quiet and with a key written past the last entry delivered
- **THEN** the connection receives no more than a listing of 1-byte values does, within 1,000 bytes
  (`TestListingReceivesNoStoredValue`)

### Requirement: A quiet listing whose check is accepted needs no names

When the watch delivered an entry and the server accepts the check consumer, a start at or below the last delivered
revision needs no names: the listing SHALL NOT ask for them, whatever was written outside the filter. If the consumer
count is exhausted, the listing SHALL check the names even when it is quiet.

#### Scenario: The last write is outside the filter

- **WHEN** a bucket is listed with a filter that does not match its last
  written key, and nothing writes a matching key
- **THEN** the listing creates one consumer to check it and asks for no names (`TestQuietListingAsksForNoNames`)

### Requirement: A core subscription handler's panic is recovered

A panic in a handler passed to `Subscribe` or `SubscribeForRequests` SHALL be recovered by the client, which SHALL log
it at error level with the message's subject, the panic and its stack, and count it as `handler_panic` on the
JetStream error metric when the client has JetStream metrics configured. The subscription SHALL go on with its next
message. A panic in a goroutine that the handler started is not covered.

#### Scenario: A Subscribe handler panics

- **WHEN** a `Subscribe` handler panics on one message and another message follows
- **THEN** the process goes on, one error record names the subject, the panic and its stack, the `handler_panic` count
  rises by one, and the handler receives the second message (`TestIntegration_SubscribeHandlerPanicIsRecovered`)

### Requirement: A request whose handler panicked is answered with a fatal error

When a `SubscribeForRequests` handler panics on a request that has a reply subject, the client SHALL send an error
reply of class `fatal`, without a code, whose message says that the handler panicked and holds nothing of the panic. A
reply that cannot be sent SHALL be logged at error level. The client SHALL send no reply for a `Subscribe` handler
that panics.

#### Scenario: A request handler panics

- **WHEN** a `SubscribeForRequests` handler panics on a request sent with `RequestClassified`
- **THEN** the caller receives an error for which `errs.IsFatal` reports true, with no code and without the panic's
  text, and the next request is answered (`TestIntegration_RequestHandlerPanicIsAnswered`)

### Requirement: The client can authenticate in each supported way

`natsclient` SHALL offer options to connect with a credentials file, an NKey seed file, a token, and a TLS configuration
that can hold a CA and a client certificate, beside the user name and password option. A client given a TLS configuration
SHALL NOT connect to a server that does not offer TLS. A client given none of them SHALL connect as it did before.

#### Scenario: A server that requires one way

- **WHEN** a server requires a credentials file, an NKey, a token, or a client certificate signed by its CA
- **THEN** a client created with the matching option connects, and one created without it does not

#### Scenario: TLS asked of a server without it

- **WHEN** a client created with a TLS configuration connects to a server that offers no TLS
- **THEN** `Connect` returns an error

#### Scenario: A renewed credentials file

- **WHEN** the credentials file is replaced with a renewed one before the old one expires, and the server then ends the
  connection
- **THEN** the client reconnects with the renewed one

### Requirement: Conflicting authentication is refused at construction

`NewClient` SHALL return an invalid-class error that names both ways when it is given two of: a credentials file, an NKey
seed file, a token, a user name and password, and user information in the URL of any server in its list. A TLS
configuration conflicts with none of them. User information in a server URL with a user name and password SHALL NOT be
refused.

#### Scenario: A token and a credentials file

- **WHEN** `NewClient` is given a token and a credentials file
- **THEN** it returns an invalid-class error naming both, and nothing is dialled

#### Scenario: A login in the URL and a token

- **WHEN** `NewClient` is given `nats://user:password@host:4222` and a token
- **THEN** it returns an invalid-class error naming the server URL's login and the token

#### Scenario: A login on a later server

- **WHEN** `NewClient` is given `nats://a:4222,nats://user:password@b:4222` and a credentials file
- **THEN** it returns an invalid-class error naming the server URL's login and the credentials file

#### Scenario: A login in the URL and a user name and password

- **WHEN** a client is created with a user name and password and a URL whose own login the server accepts
- **THEN** it connects, as it did before

#### Scenario: A client certificate and a token

- **WHEN** a server requires a client certificate and a token, and the client is given both
- **THEN** it connects

### Requirement: Unusable authentication is refused at construction

`NewClient` SHALL return an invalid-class error when it is given an empty path, an empty token or a nil TLS
configuration, or a credentials or seed file that it cannot read or that holds no usable key.

#### Scenario: A missing seed file

- **WHEN** `NewClient` is given the path of an NKey seed file that does not exist
- **THEN** it returns an invalid-class error naming the path, and nothing is dialled

### Requirement: Authentication secrets are not shown

No log line the client writes and no error that `NewClient` or `Connect` returns SHALL hold any part of a token, a
password, a seed, or the content of a credentials file. An error about a file SHALL name its path.

#### Scenario: A server refuses the login

- **WHEN** `Connect` fails because the server refuses the token, the NKey or the credentials file
- **THEN** neither the error nor the log holds any part of the secret

#### Scenario: A file with the wrong content

- **WHEN** `NewClient` is given a credentials file that holds no key
- **THEN** the error names the path and holds none of the content
