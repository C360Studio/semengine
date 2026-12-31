# Design: core-handler-panic-838

Premises are at `643b2c52`, nats.go v1.56.0. The measurements are in the
[question on PR #1229](https://github.com/C360Studio/semengine/pull/1229#issuecomment-8258769757).

## Context

- `Subscribe` (`natsclient/client.go:1122`) and `SubscribeForRequests` (`natsclient/request.go`) both make their
  subscription in `subscribeOwned`. Its native callback (`client.go:1198-1200`) is the only call of nats.go's
  `Subscribe` in production code, and runs the handler through `ownedDelivery.run` (`owned_delivery.go:43-50`), which
  defers `exit` and recovers nothing.
- JetStream handlers are recovered by `safeHandleMessage` (`stream.go:844`): Nak, an error log with the panic and the
  subject, and `recordError("handler_panic")`.
- The JetStream error metric already counts one event of core subscriptions, `late_delivery_refused`
  (`owned_delivery.go:93-105`). `recordError` does nothing on a client without metrics (`jetstream_metrics.go:286`).
- `requestCallback` turns a handler's error into a reply through `RespondError` (`errors.go:157`). A request without a
  reply subject gets none. An error with no class goes out as `fatal`, without a code.
- **How callers in this repository read `fatal` without a code.** `ClassifyMutationError`
  (`pkg/projection/mutation_client.go`) treats every classified reply whose code does not prove a refusal before the
  write as commit-unknown, and never retries it. graph-gateway logs it and answers that the request failed
  (`gateway/graph-gateway/resolve.go:79`). `RequestWithRetryClassified` retries only an attempt that got no reply.
- **The payload route.** The rule processor, objectstore and message logger decode with the product's `UnmarshalJSON` on
  the subscription's goroutine. The rule processor and the message logger hold no lock of their own while they do.
  This is from reading, not from a run.
- ADR-060 fixes how an error reply travels; its text foresees a reply for a panic. ADR-112 is not changed.

## Goals / Non-Goals

**Goals:** a panic in a core handler does not end the process, is never silent, and a request's caller is answered.
**Non-Goals:** JetStream handlers; a goroutine that a handler starts; errors the Go runtime does not let a program
recover, such as concurrent map writes; callbacks that run on the caller's own goroutine; changing any handler.

## Decisions

**D1. The client recovers the panic for both calls, around the handler.**

- *Recommended: in `natsclient`.* Every handler is covered, a product's included, with no change in it. Cost: one
  place in one package. The invocation still counts as running until the recovery has logged and replied, so `Drain`
  and `Close` wait for it as they do for any handler.
- *In each component or product.* Every present and future handler has to remember it. SemSource alone has 13.
- *Keep the crash.* Answered by the owner: no.

**D2. A request's caller gets class `fatal`, no code, and a fixed message.** The message says that the handler panicked,
and nothing of the panic.

- *Recommended: `fatal`.* No caller sends the request again by itself, which matters because the handler may have
  written before it panicked. It is also what any error without a class gets today, so callers already handle it.
- *`transient`.* A caller that retries this class would repeat the panic, and could repeat a write.
- *`invalid`.* It blames the request. That is often true, but the client cannot know it.
- *A code of its own.* No caller needs to tell this from another internal failure. One can be added when one does.

A `Subscribe` handler that answers requests by itself gets no reply sent for it: it may have replied already, and the
client cannot tell. Its caller waits out its timeout, as when such a handler returns without replying.

**D3. One error log line for each panic, with the subject, the panic and the stack, and one `handler_panic` count.**
If the error reply cannot be sent, a line says so, with the subject and the cause.

- *Recommended.* The stack replaces what the crash printed. `graph/embedding/worker.go:479` logs one the same way.
- *Add the stack to JetStream's line as well.* Useful, but not part of this defect. Not done here.
- *Limit repeated lines.* A sender that repeats a bad message writes one line each time. Nobody has hit that; the count
  shows it.

**D4. The subscription goes on after a panic.** The next message is delivered as usual.

- *Recommended.* It matches JetStream handlers and ruling 3: one bug does not take down the rest.
- *End the subscription.* One bad message would then stop a responder until a restart.

**Adopter seam.** A product does nothing. A developer who writes a handler must know two things, which the README and
the doc comments of both calls say: release locks with `defer`, and a panic in a goroutine the handler starts still
ends the process.

## Risks / Trade-offs

- **State left halfway.** A lock not released with `defer` stays held, and later calls that need it wait. In this
  repository the websocket output holds one that way while it queues a message for its clients (`websocket.go:349`); no
  panic there is known. Before this change the process would have ended instead.
- **A core NATS message is lost** when its handler panics. Core NATS keeps no copy, and it is lost today too.
- **A panic no longer triggers a restart.** An operator sees the log line and the count instead.
- **Merge order.** No open pull request touches `natsclient`: #1230 is about rule and objectstore, and #1226 and #1227
  are tool updates. Any order works.

## Migration Plan

None. Nothing is stored. Reverting the commit brings the crash back.

## Open Questions

None beyond the decisions in `proposal.md`.
