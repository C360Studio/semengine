# Proposal: refuse-reserved-publish-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:5aefdabcef4a

Track: `design` (changes a Requirement in `rule-definitions` and one in `rule-actions`). Closes #1147. Milestone
`v0.1.0-alpha.23`. **Breaking.** No gate file changes.

## Why

A rule's `update_kv` action refuses a storage bucket the framework owns. A rule's `publish` action does not, and NATS
stores a message sent to a bucket's own subject, so `"subject": "$KV.ENTITY_STATES.$entity.id"` does the refused write.
In a probe it replaced an entity with the message, and graph-ingest could no longer read that entity.

The owner decided on 2026-12-26 (#1147): "Refuse a rule whose `publish` action writes directly into a storage bucket,
as `update_kv` does. The other subject families this issue lists are the design's to argue."

## What changes

`publish` refuses three kinds of subject, besides `user.response.>` as today:

- one that starts with `$`, which holds every way found to reach a bucket;
- one in `graph.mutation.>`, the requests that change the graph;
- one that is empty or has an empty part, such as `alerts..high`.

A subject written out in the rule is refused when the rule loads, naming the rule and the action. A subject a template
fills is refused when the action runs, before anything is sent, and so is one a product's own action handler sends.

## Who breaks

A rule file with such a subject stops loading, and so does a stored rule: the processor does not start until the rule is
changed or deleted. The rule files of semteams, semboids and semmachina were not read. This finds the written ones:

```sh
grep -rnE '"subject": *"(\$(KV|O|JS|SYS)\.|graph\.mutation\.)' <rule files>
```

Of these three consumers' Go code, only semteams has an action handler that publishes. Its subject comes from its rules.

- **To write a product's own bucket,** use `update_kv`. It stores the action's `payload`, not the publish envelope.
- **To change the graph,** use the triple actions; Go code uses the graph mutation client.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A rule can no longer publish into any storage bucket, a product's own included** (D1, recommended). `update_kv`
  still writes a product's bucket. The other option refuses only the framework's buckets, as `update_kv` does.
- **Every subject that starts with a dollar sign is refused, not only the bucket ones** (D2, recommended). NATS
  reserves these by convention, and two more of them reach a bucket. The other option lists only the known ones.
- **A rule can no longer publish a graph change request** (D3, recommended). From the built-in action such a request is
  always rejected and nobody is told; from a product's handler it works even where rules may not write the graph. The
  other option leaves it.
- **A subject with an empty part is refused** (D4, recommended). NATS reports such a message as sent and delivers it to
  nobody. The other option leaves the message lost in silence.
- **A rule may still publish to a reply address, and to a subject holding `*` or `>`** (D5, recommended). Both are
  delivered today and neither reaches a bucket. The other option refuses them too, as the issue suggests.

## Not in this change

An output port whose configuration names a bucket's subject has the same hole; it is filed as #1156.
