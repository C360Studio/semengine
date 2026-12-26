# Proposal: refuse-system-output-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:313f71b68c66

Track: `design` (adds a Requirement to `component-registration`). Closes #1156. Milestone `v0.1.0-alpha.23`.
**Breaking.** No gate file changes.

## Why

A component publishes on the subject its configuration gives an output port. NATS stores a message sent to a bucket's
own subject, `$KV.<bucket>.<key>`, and nothing refuses such a port. In a probe the rule processor's `rule_events` port
wrote its notification into a key-value bucket, and made an object in an object store unreadable. `ENTITY_STATES`, which
only graph-ingest may write, is a bucket like the one in the probe.

The owner decided on 2026-12-26 (#1147) to refuse a rule whose `publish` action does this. The approved proposal for
that (#1154) refuses every subject that starts with `$`. This change closes the other way to the same write.

## What changes

An output port of kind `nats`, `jetstream` or `nats-request` with a subject that starts with `$` is refused. The error
names the port, its kind, the field and the subject. The check is in the one function that resolves every port, so it
covers this repository's components and a product's own, in the offline check and at start.

Input ports are not touched: a component may still listen on `$KV` and `$JS.EVENT.ADVISORY` subjects.

## Who breaks

A configuration with such an output port on an enabled component is refused when it is read, so the process does not
start. A product component that declares such a port in Go is refused when it is built. A disabled component's ports are
not checked, as today.

No port in semsource, semconnect, semteams, semboids, semmachina or bbops has a subject that starts with `$`, in the
JSON, YAML and Go files of the local checkouts on 2026-12-26. Files kept elsewhere were not seen.

- **To write a product's own bucket,** write it through the key-value client and declare a `kv-write` port.
- **To change the graph,** use the graph mutation client.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An output port may not name any subject that starts with a dollar sign** (D1, recommended). It is the rule approved
  for a rule's publish action, and covers every way found to reach a bucket. The other option refuses only the bucket
  subjects, which takes a list that must be kept complete.
- **Request ports are held to it too** (D2, recommended). A request sends a message to the same subject.
  The cost: a product component that asks NATS itself something, such as `$SRV.PING`, cannot declare that request as an
  output port. It can still send it. No consumer declares one today. The other option leaves request ports open.
- **The refusal is part of reading a port, not a finding of the composition check** (D3, recommended). It then stops
  the configuration before any stream is created from it. The other option reports it with the composition findings,
  after the streams exist.

## Not in this change

An output port on a graph change request or on a subject with an empty part: the composition check already refuses both.
