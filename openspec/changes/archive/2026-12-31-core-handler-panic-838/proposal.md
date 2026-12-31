# Proposal: core-handler-panic-838

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:20138eb7f22e

Track: `design`: requirements are added to `transport-client`. Package: `natsclient`. Closes #838. Design: `design.md`.
No gate file changes.

## Why

When a handler passed to `Subscribe` or `SubscribeForRequests` panics, the whole process exits. `natsclient/README.md`
says a handler panic is recovered; that is true only of JetStream handlers. Both crashes were reproduced (exit code 2).

The handlers at risk are SemEngine's query and mutation responders and its core NATS inputs, and handlers in semsource,
semteams and semboids. bbops runs several of the engine's components inside its ground station. The likeliest cause is a
product's payload type that panics while decoding a malformed message. No deployment has reported it.

The owner ruled on 2026-10-04 that a handler's panic is recovered outside a root process
([#9, ruling 3](https://github.com/C360Studio/semengine/issues/9#issuecomment-5985697767)), and answered this issue on
2026-12-31: "#838: recover the panic"
([question and measurements](https://github.com/C360Studio/semengine/pull/1229#issuecomment-8258769757)).

## What changes

- A panic in either kind of handler no longer ends the process. The subscription goes on with its next message.
- Each one is logged as an error, with the subject, the panic and the stack, and counted.
- The caller of a request whose handler panicked gets an error at once, where today it gets no reply.
- The README says what is recovered, and what is not.

## Who notices

- No build, configuration, stored record or exported Go name changes. No consumer changes code.
- A deployment that relied on the crash to restart a broken program no longer gets that restart. None is known.
- Not touched: how the program starts, how it connects, how it closes, and JetStream handlers.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The caller of a request whose handler panicked is told not to retry** (recommended). The same request would probably
  panic again, and a write may already have been made. SemEngine's own callers already read this kind of error correctly:
  a graph write is reported as "may have been saved", never as "not saved". The other option, telling the caller it may
  retry, invites repeated panics and double writes.
- **The caller learns only that the handler panicked** (recommended). The details go to the log, because a panic's text
  can hold internal data and a caller can be another program. The other option sends the text to the caller too.
- **The log line holds the stack** (recommended). Today's crash prints it, and without it a line such as "nil pointer
  dereference" does not say where. The other option is a shorter line, as JetStream handlers log today.
- **A panic is added to the count that JetStream handlers already use** (recommended). An alert on that count then covers
  every handler. The other option, a count of its own, would need a second alert.
- **A handler that stopped halfway is not repaired** (recommended). If it held a lock that it does not release on a panic,
  later calls can wait on that lock. The README says so. JetStream handlers carry the same risk. The other option, to end
  the subscription after a panic, would let one bad message stop a responder until the next restart.
