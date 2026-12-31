# transport-client Specification Delta

## ADDED Requirements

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
