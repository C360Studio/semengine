# Probe: replacing the consumer on an interest stream

Question: what happens to messages when an operator deletes the old durable consumer and starts the component again?

Run on 2026-12-16 at `e1ee5737` with the repository's pinned NATS server (v2.15.3) and nats.go v1.56.0, through
objectstore's own `Start`. For each retention and for an old consumer with ack policy `all` and then `none`, a throwaway
integration test:

1. created the input's stream (file storage, 24 h, 10 MiB, discard old) and the old consumer, delivering all;
2. published document A, which the old consumer never read;
3. started objectstore with no `ack_policy`, which failed;
4. deleted the old consumer, published document B, which the server acknowledged as sequence 2, and started objectstore;
5. waited until its consumer had nothing unread or pending, then counted the stored bodies.

`all` and `none` gave the same result in every row.

| Retention | Variant | In the stream after the deletion | After B | Bodies stored |
| --- | --- | ---: | ---: | ---: |
| `interest` | only the old consumer | 0 | 0 | 0 |
| `interest` | another application's consumer, which had acknowledged A | 0 | 1 | 1 (B) |
| `interest` | a second consumer made before the deletion, never read | 1 | 2 | 2 |
| `interest` | both of those | 1 | 2 | 2 |
| `interest` | replacement with `deliver_policy: new` | 0 | 0 | 0 |
| `limits` | only the old consumer | 1 | 2 | 2 |
| `limits` | replacement with `deliver_policy: new` | 1 | 2 | 0 |

So on an `interest` stream both documents are lost, although both publishes succeeded. Another application's consumer
saves only what it has not acknowledged yet. The second consumer, `explicit` and delivering all, saves both documents;
it was deleted after objectstore had finished them.

A `workqueue` stream refused to create the old consumer: `workqueue stream requires explicit ack` for `all`, and
`consumer in pull mode requires explicit ack policy on workqueue stream` for `none`.

Step 3 failed with `ack policy can not be updated` in every row but the two with `deliver_policy: new`. There the
server named the first difference it checks: `deliver policy can not be updated`.

A message the old consumer had delivered but not finished behaves as an unread one. On an `interest` stream with ack
policy `all`, one message pending and the consumer deleted, the stream held no message; with the second consumer it
still held that one. This was run against the server alone, without the component.

Not shown: a clustered server. The tests were not kept, since they would test the server.
