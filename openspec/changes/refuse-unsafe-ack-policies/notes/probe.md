# Probe: an existing consumer's ack policy

Question: what happens when a deployment that ran with `ack_policy` `all` or `none` is started with it removed?

Run on 2026-12-16 at `c885d1d0` with the repository's pinned NATS server (v2.15.3) and nats.go v1.56.0, through
graph-ingest's own `Start`. For each policy a throwaway integration test:

1. created the stream `ENTITY` and a durable consumer `graph-ingest-entity-wildcard` with that policy;
2. published one input and took it through that consumer (acknowledging it under `all`);
3. started graph-ingest with `DefaultConfig()`, which declares no `ack_policy`;
4. deleted the consumer and started graph-ingest again.

| Policy | Start over the old consumer | Start after deleting it |
| --- | --- | --- |
| `all` | fails | succeeds; the input is delivered from the start of the stream and acknowledged |
| `none` | fails | the same |

The failure, the same for both:

```text
Component.Start: subscription setup failed: Component.setupSubscriptions: JetStream consumer for entity_stream failed:
consumer setup failed for stream ENTITY: Client.ConsumeStreamWithConfig: consumer policy operation failed failed:
nats: API error: code=500 err_code=10012 description=ack policy can not be updated
```

The server's check is in `server/consumer.go:2603-2604` (nats-server v2.15.3). objectstore was not run: it creates its
consumer through the same `natsclient` call. The test was not kept, since it would test the server.

What the probe does not show: it published one input, so it says nothing about a stream that holds several inputs of
one entity. There, older inputs are applied late when the stream is read again, and can bring back removed facts
(`design.md`, "What reading again does in graph-ingest"; from the code, not run).

## Who sets either value

GitHub code search for `ack_policy` on 2026-12-16 in each consumer repository's default branch. No hit is a component
configuration; semmachina also sets `AckPolicy` in its own Go consumers, which are not ports of these components.

| Repository | `main` | Hits |
| --- | --- | --- |
| semsource | `06e539d0` | one recorded test result |
| semconnect | `d0d06e00` | none |
| semteams | `6d329c7f` | a UI type (`ui/src/lib/types/port.ts`) |
| semboids | `b152b66d` | two qualification scripts |
| semmachina | `4812ac1d` | none |
| boxbotix/bbops | `2b4280c4` | none |
