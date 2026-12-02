# Design: fix-832-exhausted-entity-retry

Base `506709d5`; paths are `processor/rule/` unless named. Round 2: corrections of the first ruling (PR #851 comment
7348176510) are in D2, D3, D4 and the loop-supervision section.

## Context

- **Where an update is given up.** `applyPut` completes an exhausted read with `CompleteUnread`
  (`entity_input.go:320-324`) and, after `evaluate`, completes the revision whatever each rule's outcome
  (`entity_input.go:343-352`). `evaluate` tries a rule failing transiently before any action at most three times
  (`entity_input.go:388-405`); `read` tries a failed Get three times (`entity_input.go:468-484`). `applyDelete` deletes
  the records when a rule failed, then completes (`entity_input.go:364-381`); a failed cleanup is declared `save` and
  completed too (`entity_input.go:373-375`).
- **The stop-cut path.** A retry a stop cuts short returns `errRetryStopped`, and the job leaves the revision incomplete
  for the next start's replay (`entity_input.go:317-319`, `348-350`, `378-380`).
- **Recovery owed today is per key.** `recovering` holds a key whose replayed put was superseded; the key's later put
  evaluates every rule as a bootstrap snapshot (`entity_input.go:80-85`, `314`, `325-333`); a delete ends it (`365`).
- **Re-evaluating is safe per rule, except recovery.** A revision at or below a record's `SourceRevision` changes
  nothing, except a bootstrap snapshot at that revision, which runs the recovery list again (`evaluation.go:93-96`).
  A bootstrap snapshot of a newer revision runs recovery instead of `while_true` (`evaluation.go:92`, `115-124`).
- **Completing covers earlier revisions** (`graph/follower/follower.go:385-402`). **The failure seam:** `Config.Failed`
  feeds `Stuck`, so Health is degraded (`follower.go:414-421`), and the envelope's count and degraded state
  (`follower.go:523-551`); the processor's `Failed` reports nothing today (`entity_input.go:106-117`).
- **A joined ticker exists.** `revcoalesce.Coalescer.Run` takes the pending set each window and calls its callback
  synchronously, so a slow callback delays the next window (`internal/revcoalesce/revcoalesce.go`); `follow` and
  `stopEntityInput` start and join one for debounce (`entity_input.go:570-640`).

## Goals / Non-Goals

Goal: an update whose transient retries ran out is evaluated again in the running process once the failure clears,
with no new write and no restart, and the pack reports it while it waits. Non-goals: retrying a rule that attempted an
action (actions are not undone), retrying failures not classified transient, durable journaling (#24), rule-readable
retry facts, and the message input.

## Decisions

**D1. Leave the revision incomplete and wait (accepted)**, as the stop-cut path does, releasing the lane.

**D2. Retry passes on a second `revcoalesce.Coalescer`, 5 s window (mechanism accepted).** The guarantee is a
*scheduling opportunity* every five seconds, not an evaluation: a pass takes the waiting keys and submits each to its
lane, waiting while that lane's queue is full, so a busy lane delays the pass and the next one. Each waiting entry has
a sequence number, which its queued retry carries; a retry whose entry is gone (completed or superseded) or has a newer
number does nothing. A retry that fails again re-enters the waiting set under a new number for a later pass. Retries
start nothing once input has stopped; `stopEntityInput` ends and joins the coalescer, the lanes are joined as today,
and waiting revisions stay incomplete for the next start's replay. Options rejected: a timer per update (own joins),
backoff (per-key state, little gain over three tries per pass), a configuration key (no consumer asked).

**D3. A waiting entry says what is owed, per rule (recommended)** vs re-running every rule, which repeats a recovery
another rule already ran. It holds one of: *evaluation owed* for named rules (every rule after a failed read), with
the bootstrap flag; or *cleanup owed* (D4). Recovery owed becomes per rule: the key's set of rule IDs, or every rule
when a replayed put was superseded (today's case). A rule whose bootstrap evaluation ran out stays in the set; a rule
whose evaluation finished leaves it. A later put of the key, a retry or a new write, evaluates every rule, the ones
still owing recovery as a bootstrap snapshot, so an owed recovery runs once on the first evaluable value and no other
recovery repeats; the revision holding the replay stays incomplete, so bootstrap is not complete, until the set is
empty. A tombstone ends the set, as today. Rules are looked up by ID in the live set; one removed by a reload is
dropped. A later put ends a waiting put; a non-transient failure on a retry is declared and completed as today.

**D4. Deletes: evaluation owed, then cleanup owed, and the key held (direction accepted).** A delete whose rule ran
out keeps the records and waits with *evaluation owed* for that rule; its retry evaluates that rule as not matching,
then runs the cleanup. A delete whose evaluations finished (exits run, attempted or not, saves failed or not) and
whose `DeleteAllForEntity` failed waits with *cleanup owed*: its retry runs the cleanup only, never an evaluation, so
no exit runs again. The cleanup deletes whatever keys remain, so a partial first cleanup is finished. The cleanup is
not classified, so any failure waits. While a delete waits, a later entry of its key is held, not run; one slot keeps
the latest, since nothing after the delete has run, and it runs on the lane right after the delete completes.

**D5. Report through `Failed`; declare once (accepted).** `Failed` returns the waiting keys' count with reason
`exhausted`: Health reads `N unresolved failures: exhausted N` and the envelope is degraded with that count. The first
wait of a key logs at Error and counts `exhausted`; a later pass that fails again logs at Debug and counts nothing. A
retried job does not count again in `semengine_rule_entity_updates_total`.

**D6. No bound on passes (recommended)** vs completing after N passes, which loses the work of any longer outage.

## Loop supervision

This is execution state of the processor's own delivery (ADR-111 Decision 1), not a product workflow, so no
`pkg/lifecycle` workflow models it. (1) Goal: the completion of one delivered revision. (2) Measurement: completion is
the processor's own claim to the follower; tests use independent evidence (actions run, records, the envelope). (3)
Bound: three tries per pass; passes and elapsed wait are unbounded and no attempt count is stored. This is a
component retry policy, not the skill's bounded workflow pattern. (4) Endings: success; a later completion of the key
(owed recovery carried, D3); a non-transient failure, declared and completed; a stop, which interrupts and relies on
replay. Cleanup owed stays pending until it succeeds. (5) Stall: Health and readiness stay degraded; nothing imposes a
deadline. The operator repairs the dependency or stops and restarts the pack; an unrepaired waiting delete holds its
key indefinitely, a trade-off accepted for record correctness. (6) Readers: Health consumers, `GRAPH_STATUS` readiness
consumers, the logs and the tests. No rule reads per-update attempts or reasons; #832 needs no journal (#24).

## Tests

Integration, `entity_path_integration_test.go`, each seen to fail on the base first; each reads Health and the
envelope (count, degraded, `bootstrap_complete` where a replay is involved), and actions and records as evidence.

- `TestExhaustedReadEvaluatedAgain`: Gets of one entity fail (`failGets`); it waits, not indexed; once restored, with
  no write, `on_enter` runs once, the revision is indexed, Health and the envelope are healthy.
- `TestExhaustedRuleEvaluatedAgain`: two rules with saved matches at bootstrap, the second's lookup failing until
  released: each recovery list runs once, and `bootstrap_complete` waits for the release.
- `TestOwedRecoveryFollowsLaterWrite`: as above, then a still-matching write before release: after release the second
  rule's recovery runs once (no `while_true` for it), the first's `while_true` runs, bootstrap completes after.
- `TestOwedRecoveryEndsAtTombstone`: as above, then a delete: the second rule's `on_exit` runs once, no recovery runs,
  no record remains, bootstrap completes.
- `TestExhaustedDeleteEvaluatedAgain`: a delete whose rule's lookup fails until released: `on_exit` once, no record.
- `TestCleanupOnlyRetry`: exits run and save, the cleanup fails (the exit action caps `RULE_STATE` at one more message
  with discard-new, so the exit's save lands and the cleanup's delete is refused; a probe in 2.1 confirms the server
  allows it, else `notes/2.1.md` names the replacement), the entity is recreated, then the cap is lifted: no exit runs
  twice, the recreated entity enters once after the cleanup, and its new record survives.
- `TestLaterWriteEndsTheWait`: a waiting put ends at a later write; Health and the envelope are healthy.
- `TestRetryBehindBusyLaneAndStop`: a waiting retry queued behind a held lane, then a later write, then `Stop`: the
  stale retry runs nothing, no action runs twice, `Stop` returns (the coalescer and lanes joined), and the next start
  evaluates what was left once.
- `TestFailedReadKeepsDamage` and `TestDeadlineArmFailure` change to the waiting outcome.

## Risks / Trade-offs

- **Declared cost.** One waiting entry per key and one held entry; a NATS restart during a large replay can hold one
  for every matching entity, and each pass resubmits them all. Not measured; bounded by the entity count.
- A transient failure that never clears (a deadline stream deleted under a running processor) is tried while the
  process runs; behind a waiting delete it also holds that entity's later writes.

## Migration Plan

None: nothing is stored. Health and the envelope read degraded during an outage, where they read healthy.

## Open Questions

None.
