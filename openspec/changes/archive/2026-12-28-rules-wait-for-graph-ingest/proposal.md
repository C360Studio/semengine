# Proposal: rules-wait-for-graph-ingest

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:8fca8ccebcf0

Track: `design`: three Requirements are added to `rule-processor` and one to `composed-stack`, none is changed. It
changes what happens at boot. Closes #1207. No gate file changes.

## Why

A rule that writes the graph sends its write to graph-ingest. At a process start the rule can fire before graph-ingest
answers requests. The write then fails, the firing is recorded as done, and nothing runs it again. Two ordinary cases
lose writes, reproduced in 10 of 10 test runs: 20 entities published while the program was down (8 of 20 never get the
rule's statement), and a new rule over 20 stored entities (8 to 16 of 20).
semteams (one program, `v0.1.0-alpha.16`) is very likely hit today, semmachina (rules start after graph-ingest) very
likely not. Both were read, not run.

## What changes

The rule processor's `Start` waits until graph-ingest answers a request before it takes any input (the issue's second
direction). No rule fires before that, and no action is repeated.

- It waits only when an enabled rule can write the graph: through an action that writes it or, with
  `enable_graph_integration` on, by reaching a firing cap, whose first skip writes `rule.action.capped`. An action that
  omits `max_iterations` has a cap of 3, so with that setting on most packs that only publish wait too.
- It stops asking after 15 s (`startup_attempts` × `startup_interval_ms`), logs a Warn, counts the start and runs the
  rules as today. A connection the NATS server does not read can hold it longer (ADR-112). Measured: 0.10 and 0.17 s.

| Deployment | Covered |
| --- | --- |
| graph-ingest and the rules in one program | yes, both cases, when graph-ingest answers within the limit |
| separate programs, the rules' started first | the same |
| graph-ingest answers after the limit | **no**, with a Warn |
| graph-ingest restarted alone while the rules keep running | **no** (#1211) |
| a pack's first graph-writing rule, applied live before graph-ingest answers | **no** (second decision) |

## Who notices

- Configuration, stored records, wire format, exported Go API and existing metrics stay the same. One counter is added:
  `semengine_rule_starts_without_graph_ingest_total{pack_id}`.
- A pack that can write the graph, without graph-ingest, starts up to 15 s later; a caller that allows less gets an
  error. A pack that only publishes avoids it with `enable_graph_integration` off or `max_iterations: 0`.
- Known consumers: the packs of semteams, semmachina and semboids run beside graph-ingest and wait, each for an action
  that writes the graph. Two semboids tests (`startZoneRig`) run without it and take 15 s more of their 90 s.
- During the wait a pack receives no core NATS messages, nor, before its consumer first exists, stream messages under
  `deliver_policy: new` (the default). A cron tick due then does not run.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **After 15 s the rules start anyway, with a Warn** (recommended). The other option is to fail the start: nothing
  would be lost, but a program that boots today without graph-ingest would stop booting.
- **A live rule change is not waited for** (recommended). Stored rules are applied before the start, so they are
  covered. A write is lost only when a pack with no graph-writing rule gets its first one live before graph-ingest
  answers; no known consumer has such a pack. The other option, holding a new rule set back until then, needs a
  background task and a second, waiting rule set.

Decided by the owner on 2026-12-28 (PR #1209): graph-ingest restarted alone is documented here and fixed in
`v0.1.0-beta.3` (#1211); writes lost when a program **stops** under load wait until after the tag (#1210).
