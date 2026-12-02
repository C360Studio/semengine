# Design: fix-832-exhausted-entity-retry

Base `506709d5`. Paths are `processor/rule/` unless named.

## Context

- **Where an update is given up.** `applyPut` completes an exhausted read with `CompleteUnread` (`entity_input.go:320-324`)
  and, after `evaluate`, completes the revision whatever each rule's outcome (`entity_input.go:343-352`). `evaluate`
  tries a rule failing transiently before any action at most three times (`entity_input.go:388-405`); `read` tries a
  failed Get three times (`entity_input.go:468-484`). `applyDelete` deletes the records when a rule failed, then
  completes (`entity_input.go:364-381`); a failed cleanup is declared `save` and completed too (`entity_input.go:373-375`).
- **The stop-cut path.** A retry a stop cuts short returns `errRetryStopped`, and the job leaves the revision incomplete
  for the next start's replay (`entity_input.go:317-319`, `348-350`, `378-380`).
- **Re-evaluating is safe per rule.** A revision at or below a record's `SourceRevision` changes nothing, except a
  bootstrap snapshot at that revision, which runs the recovery list again (`evaluation.go:93-96`). So a rule that
  already saved for an update can be evaluated again with no effect on a live update, but not on a bootstrap one.
- **Completing covers earlier revisions.** `Follower.Complete` and `CompleteUnread` complete the revision and every
  earlier revision of the key (`graph/follower/follower.go:385-402`).
- **The existing failure seam.** The follower's `Config.Failed` reports the plug-in's unresolved writes; `Stuck` names
  them, so `Health` is degraded (`graph/follower/follower.go:414-421`), and the envelope counts them and reads degraded
  (`graph/follower/follower.go:523-551`). The rule processor passes a `Failed` that reports nothing, on the premise that
  a failure is final (`entity_input.go:106-117`).
- **A joined ticker exists.** `internal/revcoalesce.Coalescer` keeps the greatest revision per key and hands the set to
  a callback once per window, in the `Run(ctx)` shape; `follow` and `stopEntityInput` already start and join one for
  debounce (`entity_input.go:570-640`).

## Goals / Non-Goals

Goal: an update whose transient retries ran out is evaluated again in the running process once the failure clears,
with no new write and no restart, and the pack reports it while it waits. Non-goals: retrying a rule that attempted an
action (actions are not undone; at-least-once stays as is), retrying failures not classified transient, durable
journaling (#24), and changing the message input.

## Decisions

**D1. Leave the revision incomplete and wait (recommended)** vs (a) complete as today and only report it, which keeps
the loss the issue describes, or (b) keep retrying on the lane, which holds every other key hashed to that lane for the
whole outage. Recommended: on an exhausted transient failure the job records a waiting entry for its key and returns
without completing, as the stop-cut path does. Adopter seam: none; the outcome is visible only as Health and the
envelope. Doing nothing keeps the loss.

**D2. One retry ticker: a second `revcoalesce.Coalescer` with a fixed 5 s window (recommended)** vs (a) a timer per
waiting update, which needs its own joins, (b) exponential backoff, which needs per-key state and gains little, since
each pass already makes three tries, or (c) a configuration key, which no consumer asked for. Each window, the callback
submits every waiting key to its lane under the coalescer's context, as `submitBatch` does. `follow` starts it beside
the debounce coalescer and `stopEntityInput` joins it; at a stop the waiting revisions stay incomplete and the next
start's replay redoes them.

**D3. Try again only what failed (recommended)** vs evaluating every rule again, which re-runs a bootstrap recovery
that already ran (`evaluation.go:93-96`). The waiting entry keeps the revision, whether it is a delete, the bootstrap
flag, and the IDs of the rules that ran out; an exhausted read keeps no IDs, meaning every rule. When it runs, the
rules are looked up again by ID in the live set, so a rule removed by a reload is dropped. A put re-reads the entity;
a newer revision or none is handled as today: a later entry does its work.

**D4. A waiting delete holds its key (recommended)** vs letting a later entry supersede it as it supersedes a waiting
put, which would evaluate a recreated entity over the deleted one's records (against "A delete applies before a
recreated entity"). A delete waits when a rule ran out, keeping the records so the retried `on_exit` can read them, or
when its record cleanup failed, which today is declared and completed, leaving records a recreated entity would read as
its previous state; the cleanup is not classified, so any failure waits. While a delete waits, a later entry of its key
is held, not evaluated: one slot keeps the latest, since nothing after the delete has run, and it runs on the lane right
after the delete completes. A later entry of a key with a waiting put runs as usual and ends the wait.

**D5. Report through `Failed`; declare once (recommended)** vs a new `Stuck` sentence of the processor's own, which
leaves the envelope ready. `Failed` returns the number of waiting keys with the reason `exhausted`, so Health reads
`N unresolved failures: exhausted N` and the envelope is degraded with that count. The first time a key waits, the
failure is logged at Error and counted `exhausted` as today; a later pass that fails again logs at Debug and counts
nothing, so an hour-long outage writes one line per update, not one every five seconds. A retried job does not count
again in `semengine_rule_entity_updates_total`.

**D6. No bound on tries (recommended)** vs giving up after N passes, which brings the loss back for any outage longer
than N passes. Loop supervision: the goal is the revision's completion, measured by the follower, not the job; the
update ends at success, at a later completion of its key after a waiting put (which completes the earlier revision
too and drops the waiting entry), or at a stop; a failure that never clears is visible in Health, the envelope and the
one Error line.

## Tests

Integration, `entity_path_integration_test.go`, each seen to fail on the base first:

- `TestExhaustedReadEvaluatedAgain`: every Get of one entity fails (`failGets`); after `exhausted` is counted, Health
  names one unresolved failure and the revision is not indexed; reads are restored, and with no new write the rule's
  `on_enter` runs once, the revision is indexed and Health is healthy.
- `TestExhaustedRuleEvaluatedAgain`: two bootstrap rules with saved matches, the second's lifecycle lookup failing
  transiently until released; after release each recovery list runs exactly once.
- `TestExhaustedDeleteEvaluatedAgain`: a delete whose rule's lookup fails until released runs `on_exit` once afterwards
  and leaves no record.
- `TestLaterWriteEndsTheWait`: a waiting put is dropped when a later write of the key is handled; Health is healthy.
- `TestRecreateWaitsForWaitingDelete`: an entity deleted while its rule's lookup fails, then recreated, enters afresh
  only after the release, once the delete's `on_exit` ran and its records were removed.
- `TestFailedReadKeepsDamage` and `TestDeadlineArmFailure` change to the waiting outcome.

## Risks / Trade-offs

- **Declared cost.** Waiting entries are one map entry per key, at most one per entity, with one held entry; a
  restart of NATS during a large replay can hold one for every matching entity, and each pass resubmits them all. Not
  measured; bounded by the entity count.
- A failure that is transient but never clears (a deadline stream deleted under a running processor) is tried every
  five seconds for as long as the process runs, at Debug after the first Error line. Behind a waiting delete, such a
  failure also holds every later write of that one entity.
- A later write supersedes a waiting bootstrap update as a live one, so its recovery list does not run; today's
  exhausted read loses it the same way.

## Migration Plan

None: nothing is stored. Deployments see Health and the envelope degraded during an outage, where they read healthy.

## Open Questions

None beyond the decisions above.
