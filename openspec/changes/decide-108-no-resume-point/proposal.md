# Proposal: decide-108-no-resume-point

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:4e1c50138c46

Track: `quick`: one README paragraph. No spec Requirement is added, no capability under `openspec/specs/` is touched,
and no code, configuration or exported surface changes. Closes #108.

## Why

Every start of graph-index reads every stored entity again and refuses queries until it has. #108 asks whether it should
instead store how far it got and continue from there (a *resume point*), and says to measure first. The per-entity
record from #765 is now in, and a restart over an unchanged store writes nothing.

Measured on `main` on 2026-12-29, three runs each, on an Apple M3 Pro
(<https://github.com/C360Studio/semengine/issues/108#issuecomment-8191639567>):

| Time until queries are answered | 10,000 entities | 40,000 | 100,000 |
| --- | --- | --- | --- |
| One lane (the default) | 3.2 s | 13 s | 33 s |
| `workers: 4` | 1.0 s | 4.2 s | 11 s |
| `workers: 16` | 0.4 s | 1.8 s | 4.6 s |

Before the record, 40,000 entities took about 38 minutes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **No resume point for graph-index (recommended).** Every start keeps reading every entity.
  - *What it would save:* at most the times above, and only for entities nobody wrote since the stop. SemSource sends
    its whole seed again on every boot (#765), which gives every entity a new revision, so it would save
    SemSource little or nothing.
  - *What it would cost:* a stored position is only safe with six more pieces (#108, comment of 2026-11-27): a stored
    list of failed and damaged entities, writes in the right order, deletes made while it was down, a replaced store, a
    change to the indexing rules, and one position per component. A mistake in any of them is an index that says it is
    ready and gives wrong answers.
  - *What it would lose:* today each start compares every entity with its record. A resume point drops that check.
  - *Other option:* design a resume point now, as its own change.
- **Point operators to `workers` (recommended).** It is an existing setting, and four lanes cut the wait to about a third.
  The default stays at one lane. The load that more lanes put on NATS during a restart was not measured. Other option:
  leave `workers` out of the paragraph.

If a deployment later finds a restart too slow with `workers` raised, that is a new issue with its own numbers.

## What changes

`processor/graph-index/README.md`, "Replay on every start". Its last sentence, "Resuming instead is an open decision",
goes. The paragraph will say that the wait grows with the number of entities, give the measured times for one and four
lanes at 40,000 entities with the host they were measured on, name `workers` as the way to shorten it, and say that
graph-index keeps no resume point because each start's comparison with the records is also its check.

## Not in scope

The first build over a store with no records, the other components that replay `ENTITY_STATES` (#750), and #765.

## Impact

A documents-only pull request. No consumer's build or configuration changes. No other pull request is open.
