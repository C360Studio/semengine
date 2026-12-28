# Proposal: rules-wait-for-graph-ingest

Approved-by:

Track: `design`: two Requirements are added to `rule-processor` and one to `composed-stack`, none is changed. It changes
what happens at boot. Closes #1207. No gate file changes.

## Why

A rule that writes the graph sends its write to graph-ingest. At a process start the rule can fire before graph-ingest
answers requests. The write then fails, the firing is recorded as done, and nothing runs it again. Two ordinary cases
lose writes, reproduced in 10 of 10 test runs: 20 entities published while the program was down (8 of 20 never get the
rule's statement), and a new rule over 20 stored entities (8 to 16 of 20).
semteams is very likely hit today: it runs both in one program, on `v0.1.0-alpha.16`. semmachina very likely is not: its
rule processor starts in a later step than graph-ingest. Their code and configuration were read, not run.

## What changes

The rule processor's `Start` waits until graph-ingest answers a request before it opens any input (the issue's second
direction). No rule fires before that, so the start itself refuses no write, and no action is repeated.

- It waits only when an enabled rule can write the graph. A pack that only publishes starts as today.
- It waits at most 15 s (`startup_attempts` × `startup_interval_ms`, which already limit the wait for the bucket and
  can be raised). Then it logs a Warn and starts the rules as today. In one program it waited 0.10 and 0.17 s;
  graph-ingest starts in 1.9 s over 300,000 entities on a Mac.

| Deployment | Covered |
| --- | --- |
| graph-ingest and the rules in one program | yes, both cases |
| separate programs, the rules' started first | yes, when graph-ingest answers within the limit; later than that, no |
| graph-ingest restarted alone while the rules keep running | **no** |

**Not covered, and what it costs.** Someone who runs graph-ingest as a program of its own and restarts only that one
still loses writes: 8 of 20 in a probe with 20 inputs waiting, each an Error line and a count in
`semengine_rule_action_failures_total`. semteams and semmachina both run the two in one program.

## Who notices

- Configuration, stored records, wire format, exported Go API and metric names stay the same.
- A program with a graph-writing rule and no graph-ingest starts up to 15 s later, then behaves as today. So does a
  consumer's test that starts such a pack alone; one that gives `Start` under 15 s then fails.
- During the wait a pack receives no core NATS messages, which NATS does not keep, and a cron tick due then is reported
  as missed.

## Not included

A pack whose name sorts before `graph-ingest` loses writes when the program **stops** under load (#1210, found here; no
known consumer has such a name).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **graph-ingest restarted alone stays uncovered, and the documents say so** (recommended). Covering it means running a
  failed rule again, which can repeat an earlier action of its list; semteams has a list with `publish_agent` before
  `add_triple`. It fits `v0.1.0-beta.3`.
- **After 15 s the rules start anyway, with a Warn** (recommended). The other option is to fail the start: nothing
  would be lost, but a program that boots today without graph-ingest would stop booting.
- **#1210 is fixed on its own, after this tag** (recommended). The other option is to add it here: a small change to the
  order in which every program stops its components.
