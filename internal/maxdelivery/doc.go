// Package maxdelivery counts and logs each message a JetStream consumer stops delivering at its
// delivery limit, from the notices the NATS server keeps in the MAX_DELIVERY_EVENTS stream.
//
// When a consumer has delivered a message as many times as its delivery limit allows and the
// message is still not acknowledged, the server stops delivering it (the message is parked) and
// publishes a max-deliver notice. config.StreamsManager.EnsureStreams creates MAX_DELIVERY_EVENTS
// to keep those notices; an Observer binds the shared durable consumer
// semengine-max-delivery-observer on it, and for each notice increments a counter labelled with
// the stream and consumer, writes an error-level log record, and then acknowledges the notice.
//
// Handling is at least once: a notice is counted before it is acknowledged, so a lost
// acknowledgement can count it twice but never not at all. Every observer on one NATS account
// binds the same durable, so the server hands each notice to one of them, and notices stored
// while no observer ran are handled when one starts. The observer never creates its stream, and
// Start fails when the stream is missing, the client is not connected, or the server refuses the
// consumer. The package README lists the NATS permissions a restricted user needs.
package maxdelivery
