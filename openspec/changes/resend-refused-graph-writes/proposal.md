# Proposal: resend-refused-graph-writes

Approved-by:

Track: `design`: it adds Requirements and touches three capabilities. Closes #1211. No gate file changes.

## Why

A rule that writes the graph sends its write to graph-ingest. When graph-ingest does not answer, the write fails, the
firing is recorded as done, and nothing runs it again. At a process start this no longer happens (#1207). Two cases are
left, both reproduced:

- **graph-ingest restarts alone while the rules run.** 5 to 8 of 20 waiting entities never got the rule's statement;
  under load, 769 to 803 of 3,000.
- **A running pack gets its first graph-writing rule before graph-ingest answers.** Its write was lost in 5 of 5 runs.

Running the whole action list again is no answer: a list can hold an action that already ran, such as one that starts
an agent, before the write.

## What changes

The write itself waits and is sent again, from where it stands in its list. No action before it runs again, and those
after it run once it is done. With a prototype, both cases and the load run lost nothing, and each earlier action ran
once.

- **Only a write that graph-ingest certainly did nothing for is sent again.** That is proven in three cases: the client
  was not connected, nothing was subscribed to take the request, or graph-ingest replied that it has not started yet.
- It covers every graph write of a rule (triples, reconcile, workflow actions, the statement about a reached cap, and a
  product action's `AddTriple`), and the read of an entity's workflow state that a rule's conditions need.
- It works for entity, message, deadline and cron rules alike.

## Who notices

- Configuration, stored records, wire format, exported Go API and metrics stay the same. Nothing is added to them.
- Start is unchanged. No message is acknowledged earlier: a message whose rule waits stays in progress.
- While a write waits, whatever is queued behind it waits too, rules that only publish included. A cron rule skips a
  tick that comes due while its last one waits.
- A program without graph-ingest is not slowed again: its start has already waited. Only a pack that gets its first
  graph-writing rule live there waits, once.

## Still lost, each with an Error line and a count, as today

- A write in an outage that lasts longer than the limit (first decision).
- A write that may have arrived: graph-ingest was killed or hung with the request in flight (second decision).
- A write still waiting when the rules' own program stops. Writes lost at a stop are #1210.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **When graph-ingest stays away, rules stop waiting for it after 15 seconds** (recommended). This is the time a start
  already waits, set by the same two settings. It is counted once for each outage; after it, writes fail at once, as
  today, until one succeeds. The other option is to wait for as long as the outage lasts: nothing would be lost while
  the rules run, but a long outage would also hold up rules that never write the graph.
- **A write that may have arrived is not sent again** (recommended, as today). The other option is to send it again.
  That covers a killed graph-ingest, where up to eight requests of a pack can be in flight, but it can put back a
  statement that something else removed in between.
