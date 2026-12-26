# Proposal: refuse-uncaptured-port-subjects

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:c06d8ec561ef

Track: `design` (adds Requirements to `config-loading`). Closes #1142. Milestone `v0.1.0-alpha.23`. **Breaking.**
No gate file changes.

## Why

A JetStream port names a stream and the subjects it uses on it. The stream stores only the subjects its own declaration
lists, and nothing compares the two. An output port on another subject passes `Validate` and boots, and its first publish
fails with `nats: no response from stream`. An input port on another subject also boots, and never receives a message:
the server accepts its consumer and nothing is logged.

The owner decided on 2026-12-26 (#1142): "Refuse a port whose subject its stream does not declare."

## What changes

`Config.Validate`, the offline check and `EnsureStreams` refuse such a configuration before any stream is created. The
error is the one that already lists a port's stream policy mismatches. Each line names the stream, component, port,
subject and what the stream's declaration lists.

- An **output** port is refused when it can publish a subject that none of the stream's subjects stores. The stream's
  subjects are judged together: `a.>` is accepted on a stream that lists `a.*` and `a.*.>`.
- An **input** port is refused when one of its subjects can match nothing the stream stores.

## Who breaks

A configuration with such a port on an enabled component no longer loads. Read on 2026-12-26 at the commits in
`design.md`: semsource, semconnect, semteams, semboids, semmachina and bbops. **None of their configurations is
refused.** Configurations kept elsewhere could not be read.

An operator who is refused has two ways out:

- **Correct the port's subject,** when it is a mistake.
- **Change the stream's subjects,** if the stream is operator-configurable, by adding the subject to its `streams` entry.
  On a stream that exists, the new list is applied at boot. A stream with no entry needs a whole one, with its bounds
  unless it is archival. The framework's `MAX_DELIVERY_EVENTS` stream refuses an entry.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Input ports are checked too, by a weaker rule** (D2, recommended). An input that listens more widely than its stream,
  such as `orders.>` on a stream of `orders.new.>`, works today and gets everything stored, so it stays accepted. One
  that can never receive anything is refused. The other options are to hold inputs to the output rule, which refuses
  that working configuration, or to check outputs only, which leaves the silent case.
- **An output port wider than all its stream's subjects together is refused** (D1, recommended). `orders.>` on a stream
  of `orders.new.>` can publish `orders.old`, which fails. The cost: a port written more widely than what its component
  really publishes works today and must be narrowed. The other option refuses only a port that shares no subject with
  its stream.
- **When two output ports share an archival stream that has no entry, the first port's subjects decide** (D3,
  recommended), as they do today, and a second port with other subjects is refused. The way out is an entry that lists
  both. The other option adds every port's subjects to the stream, which changes which stream is created.

## Not in this change

A port that a component builds in Go, and a port whose stream this configuration does not declare, are not compared, as
with a port's stream policy. #1141, #1143 and #1144 follow in the same code.
