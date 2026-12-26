# Design: refuse-reserved-publish-subjects

Premises are at base `17bd6116`. Probes ran on 2026-12-26 with nats-server 2.15.3 and nats.go v1.56.0, as test files
compiled in with `-overlay`; their code and output go in `notes/probes.md`.

## Context

- `processor/rule/builtin.go:19,90,162`: the publish check at load knows one family, `user.response.>`.
- `processor/rule/outputs.go:79`: the same check at send. Every handler's publish passes here, the built-in's
  (`builtin_run.go:125`) and a product's, so one check here covers every filled subject.
- `processor/rule/builtin.go:119` and `builtin_kv.go:47`: `update_kv` checks a literal bucket at load and a templated
  one at run with `kvcatalog.CheckGenericWrite`, which refuses only the framework's buckets.
- `processor/rule/execution_context.go:208-233`: a `$` that starts none of `expression.SubstitutionPrefixes()` is
  ordinary text, so `$KV` stays as written and a check at load can tell it from a template.
- `processor/rule/builtin_run.go:79`: an empty filled subject is refused at run; an empty written one loads.
- `processor/rule/publisher.go:141`: the rule-event notification does not go through the outputs. Its subject is a
  port's, set by the flow configuration (#1156).

What the probes showed:

| Subject published | Result |
| --- | --- |
| `$KV.ENTITY_STATES.<id>`, running graph-ingest | stored; reading the entity fails with `graph_state_reset_required` |
| `$JS.edge.API.$KV.<bucket>.<key>`, server with JetStream domain `edge` | stored in the bucket |
| the same with no domain, or another domain's name | not stored |
| `$O.<bucket>.M.<name>`, `$O.<bucket>.C.<id>` | the object can no longer be read |
| `graph.mutation.entity.delete`, the publish envelope | sent, no error; the entity stays |
| the same, a valid delete request from a handler, triple writes off | the entity is deleted |
| `a..b`, `a.`, `.a` to a subscriber of `a.>` | sent, no error; not delivered |
| `b..b`, `b.` to a stream on `b.>` | `nats: no response from stream` |
| `a.*.b`, `a.>`, `a.x*` | delivered, and stored by a stream, as ordinary text |

## Goals / Non-Goals

Goals: no rule action writes a storage bucket by publishing; a refused subject says which rule it breaks.

Non-goals: output ports (#1156); `update_kv` itself; what a NATS account may publish; a stream a product configures to
copy one subject onto another.

## Decisions

### D1. Which buckets

- **(a) Every bucket (recommended).** One rule on the subject. A rule that writes a product's bucket this way changes to
  `update_kv`, which checks the key and can merge. Cost: that rule breaks although it does no harm.
- (b) Only the framework's. Needs the bucket read out of the subject, in each of the forms in the table, and leaves two
  ways to write a product's bucket. Object stores have no catalogue row, so content storage would stay open.

### D2. How the bucket subjects are recognised

- **(a) The subject starts with `$` (recommended).** Covers `$KV`, `$O` and `$JS.<domain>.API.$KV`, and also `$SYS` and
  the JetStream requests. It also catches a misspelt token at the start, such as `$mesage.topic`, which today is sent
  as written. Cost: a product with its own subject starting with `$` must rename it.
- (b) A list: `$KV`, `$O`, `$JS`, `$SYS`. The issue's own list missed `$O`; a list is wrong again at the next name.

At load, a subject that starts with one of the substitution prefixes is a template, checked once it is filled.

### D3. `graph.mutation.>`

- **(a) Refuse (recommended).** The built-in's envelope is never a valid request, so the action is counted as published
  and does nothing. A handler's request works without an answer, so a rejection is lost, and it goes round the setting
  that turns a rule's graph writes off (`outputs.go:89`) and the source the outputs stamp. Cost: a handler that creates
  or deletes entities this way changes to `pkg/projection.MutationClient`.
- (b) Leave. The owner's words cover buckets only, and `ENTITY_STATES` is still written by graph-ingest here.

The family is spelled by `graphmutation.SubjectFamily`, which this package already imports.

### D4. An empty subject or part

- **(a) Refuse (recommended).** Most often a template filled with an empty value. The message is lost and counted as
  sent. At load, a subject that is missing or empty is refused by the same check, instead of failing on every run.
- (b) Leave, and file it as its own defect.

### D5. `_INBOX.>`, `*` and `>`

- **(a) Leave (recommended).** A message can carry its sender's reply address, and a rule that answers it publishes to
  `_INBOX.…`. NATS delivers `*` and `>` in a published subject as ordinary text. No probe shows harm from either.
- (b) Refuse both, as the issue suggests.

### Adopter seam

A rule author who knows none of this gets an error naming the rule, the action's position, the subject and the reason,
and for a `$` subject the action to use instead. A product's handler gets the same error, classified invalid, from
`Outputs.Publish`. Nothing new is exported, and there is no setting.

### Tests

Named examples, not generated ones: the check reads the start of the subject and its empty parts, with no history. They
cover, each seen to fail first: a written subject of each kind at load in every action list; the same subjects from a
template and from a product handler, with the publisher not called; the neighbours that stay accepted (`KV.x`,
`graph.mutations.x`, `graph.mutation`, `a.$KV.b`, `_INBOX.x`, `a.*.b`, a template that starts the subject). One
integration test runs the issue's case: the bucket's key is unchanged after the rule fires.

## Risks / Trade-offs

- A rule whose template sometimes fills an empty part now fails that action, with an error and a failure count, where
  the message was lost before.
- The check reads the subject as the rule sends it. A server that maps another subject onto a bucket is not covered.

## Migration Plan

`processor/rule/MIGRATION.md` gains a `v0.1.0-alpha.23` section: what is refused, the search command and what to use
instead. No stored data changes. A stored rule that is refused stops the processor at start, as any refused rule does;
correct or delete it before the upgrade.

## Open Questions

None beyond the decisions above.
