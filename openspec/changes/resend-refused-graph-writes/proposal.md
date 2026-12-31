# Proposal: resend-refused-graph-writes

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:692c91258dad

Track: `design`: it adds Requirements and touches three capabilities. Closes #1211. No gate file changes.

## Why

A rule that writes the graph sends its write to graph-ingest. When graph-ingest does not answer, the write fails, the
firing is recorded as done, and nothing runs it again. At a process start this no longer happens (#1207). Two cases are
left, both reproduced:

- **graph-ingest restarts alone while the rules run.** 5 to 8 of 20 waiting entities never got the rule's statement;
  under load, 769 to 803 of 3,000.
- **A running pack gets its first graph-writing rule before graph-ingest answers.** Its write was lost in 5 of 5 runs.

Running the whole list again is no answer: it can hold an action that already ran, such as one that starts an agent.

## What changes

The refused write waits where it stands in its list and is sent again. No action before it runs again, and those after
it run once it is done. With a prototype, both cases and the load run lost nothing.

- **Only a write that graph-ingest certainly did nothing for is sent again.** That is proven in three cases: the client
  was not connected, nothing was subscribed to take the request, or graph-ingest replied that it has not started yet.
- It covers every graph write of a rule (triples, reconcile, workflow actions, the statement about a reached cap, and a
  product action's `AddTriple`), and the read of an entity's workflow state for a rule's conditions, in every rule kind.

## Who notices

- Configuration, stored records, wire format, exported Go API and metrics stay the same. One reply says more: a
  transient refusal of a write that carried no code after graph-ingest's start now carries the existing `internal`.
- Start is unchanged. A message whose rule waits stays in progress, not acknowledged. Whatever is queued behind it
  waits too, rules that only publish included. A cron rule skips a tick that comes due while its last one waits.
- **A pack with a core NATS input can lose messages it evaluates today**, if more arrive during a wait than the NATS
  client holds: 500,000 messages or 64 MiB, so 33,000 messages or 4.3 MiB a second for 15 s. Of the consumers only
  semboids has such an input, and it runs graph-ingest in the same program, so graph-ingest does not restart alone.
- A product's own lifecycle manager or reconciler can be called again for one action, so a repeated call must be safe.
  semmachina's reconciler, which can make several writes in one call, is.

## Still lost, each with an Error line and a count, as today

- A write in an outage that lasts longer than the limit (first decision).
- A write that may have arrived: graph-ingest was killed or hung with the request in flight (second decision).
- A write still waiting when the rules' own program stops, and those of the work it finishes while stopping, which no
  longer wait. Writes lost at a stop are #1210.

## Decisions you are making by approving

The owner chose the recommended option of both on 2026-12-31:
<https://github.com/C360Studio/semengine/pull/1233#issuecomment-8262090153>

- **When graph-ingest stays away, rules stop waiting for it after 15 seconds** (recommended). This is the time a start
  already waits, set by the same two settings; graph-ingest answered 0.5 s after a restart over 22,000 entities, and
  within 2 s over 300,000. It is counted once for each outage; after it, writes fail at once, as today, until
  graph-ingest replies again. The other option is to wait for as long as the outage lasts: nothing would be lost while
  the rules run, but a long outage would also hold up rules that never write the graph.
- **A write that may have arrived is not sent again** (recommended, as today). The other option is to send it again.
  That covers a killed graph-ingest, where up to eight requests of a pack can be in flight, but it can put back a
  statement that something else removed in between.
