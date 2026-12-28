# Proposal: rules-wait-for-graph-ingest

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:8bfed8fd58c9

Track: `design`: three Requirements are added to `rule-processor` and one to `composed-stack`, none is changed. It
changes what happens at boot. Closes #1207. No gate file changes.

## Why

A rule that writes the graph sends its write to graph-ingest. At a process start the rule can fire before graph-ingest
answers requests. The write then fails, the firing is recorded as done, and nothing runs it again. Two ordinary cases
lose writes, reproduced in 10 of 10 test runs: 20 entities published while the program was down (8 of 20 never get the
rule's statement), and a new rule over 20 stored entities (8 to 16 of 20).
semteams is very likely hit today: it runs both in one program, on `v0.1.0-alpha.16`. semmachina very likely is not: its
rule processor starts in a later step than graph-ingest. Their code and configuration were read, not run.

## What changes

The rule processor's `Start` waits until graph-ingest answers a request before it takes any input (the issue's second
direction). No rule fires before that, and no action is repeated.

- It waits only when an enabled rule can write the graph: through an action that writes it or, with
  `enable_graph_integration` on, by reaching a firing cap, whose first skip writes `rule.action.capped`. An action that
  omits `max_iterations` has a cap of 3, so with that setting on most packs that only publish wait too.
- It waits at most 15 s (`startup_attempts` × `startup_interval_ms`, which already limit the wait for the bucket and
  can be raised). Then it logs a Warn and starts the rules as today. In one program it waited 0.10 and 0.17 s.

| Deployment | Covered |
| --- | --- |
| graph-ingest and the rules in one program | yes, both cases, when graph-ingest answers within the limit |
| separate programs, the rules' started first | the same |
| graph-ingest answers after the limit | **no**, with a Warn |
| graph-ingest restarted alone while the rules keep running | **no** (#1211) |

Restarting only graph-ingest lost 8 of 20 writes in a probe. semteams, semmachina and semboids run both in one program.

## Who notices

- Configuration, stored records, wire format, exported Go API and metric names stay the same.
- A pack that can write the graph, in a program without graph-ingest, starts up to 15 s later. A caller that gives
  `Start` less time than that now gets an error. A pack that only publishes avoids it with `enable_graph_integration`
  off or `max_iterations: 0`.
- Known consumers: the packs of semteams, semmachina and semboids wait, each for an action that writes the graph; the
  firing cap adds none. None runs rules without graph-ingest, except two semboids tests (`startZoneRig`), whose start
  takes 15 s more of their 90 s. semsource, semconnect and bbops run no rules.
- During the wait a pack receives no core NATS messages, nor, before its consumer first exists, stream messages under
  `deliver_policy: new` (the default). A cron tick due then is reported as missed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **After 15 s the rules start anyway, with a Warn** (recommended). The other option is to fail the start: nothing
  would be lost, but a program that boots today without graph-ingest would stop booting.

Decided by the owner on 2026-12-28 (PR #1209):

- graph-ingest restarted alone is documented here and fixed in `v0.1.0-beta.3` (#1211).
- A pack whose name sorts before `graph-ingest` loses writes when the program **stops** under load. That waits until
  after the tag (#1210); no known consumer has such a name.
