# Design: rule-core-14-deadline

Split plan PR 14 (#703). Base `52985d86`. Main paths are `processor/rule/` unless named. "Probe §n" is the probe of
NATS scheduled messages on #703 (comment 7163279874), run with nats.go v1.55.0 against nats-server v2.15.3 in process
and the `nats:2.15.0-alpine` image. Both are still the versions `go.mod` and the fixture pin. Lines the probe marks
*source* are not promised (ADR-112).

## Context

- **Rulings.** The owner chose NATS scheduled messages after a probe. A firing is re-checked against stored state and
  dropped when stale, never cancelled by deleting a timer (#703, 2026-11-21). The 2026-12-01 ruling (comment
  7310413991) moved cron to robfig and kept deadlines on one-shot messages. PR 11 constrains nothing here (comment
  7315193003), so the target shape's "PR 14 adds deadlines to PR 11's timer input" no longer applies. ADR-111 Question
  6 already says deadlines stay on one-shot messages. Decision 4 rejects timer-driven re-dispatch (D8).
- **What the record already keeps.** `TransitionAt` and `Iteration` change only on entry, recovery and exit
  (`evaluation.go:139-145`), so the issue's note that the transition time is rewritten on every evaluation is out of
  date. A recovery also bumps `Iteration` and re-stamps the entry time, so neither field can identify the entry a
  deadline counts from.
- **Gates that leave an entry unrecorded.** When the cooldown holds a call, nothing is saved. An entry held by every-N
  keeps the old record (`evaluation.go:158-167`).
- **What a firing can reuse.** Each key's evaluations run one at a time on a keyed lane (`delivery.go:20-27`). One
  copy of a pack runs its entity rules (`rule-processor` spec, "One copy of a pack with entity rules"). `fire` takes
  a kind with its gates (`fire.go:117-130`). A JetStream input already has a heartbeat delivery, a cap on live
  deliveries and settlement by `decide` (`input.go:114-316`, `settle.go:69-111`). Consumers may be created only from
  `input.go` (`internal/harness/contract/consumerpolicy_test.go:43`). The record is saved after the actions, behind a
  revision check (`evaluation.go:197-217`).
- **NATS behaviour (probe).** A schedule survives a clean restart and a `docker kill`. It fires once when the server
  comes back, never early, 0-6 ms late while the server is up and at most 470 ms late after a restart (§1, §2). Due
  times are whole seconds, with the fraction cut off (§2). The fired message carries the schedule's body (output
  line Q1a). No duplicate was seen, but store-then-purge leaves a crash window for one (§2, *source*). A second
  schedule on one subject replaces the first (§3). `MaxAge` or discard-old eviction drops a pending schedule with no
  error. Discard-new is refused, and `MaxMsgsPerSubject: 1` is accepted (§4).
- **Stream bounds.** `EnsureStream` refuses to create a stream with no positive `MaxAge` and `MaxBytes`
  (`natsclient/stream_bounds.go:80-97`, `stream.go:148-195`).

## Goals / Non-Goals

Goal: an entity rule runs `on_deadline` once when its condition has held for an entity for `deadline` of wall-clock
time since the recorded entry. Leaving the condition early cancels the firing, and entering again starts a fresh one.
A restart neither loses a pending deadline nor fires a stale one. Non-goals: deadlines on message or cron rules;
repeating deadlines; cancelling by deleting timers; semboids' tick-counted linger, which stays in semboids.

## Decisions

**D1. Rule shape.** `Definition` gains `Deadline string` (`deadline`) and `OnDeadline []Action` (`on_deadline`).
`Load` refuses, enabled or not, naming the field: a deadline that is not a Go duration from 1 s to 720 h; one field
without the other; either field on a cron rule or on a rule with no `entity.pattern`; and a deadline with a `cooldown`
or with `fire_every_n_events` above 1. `on_deadline` actions are checked like `on_enter`'s. All seven places that walk
the action lists (`apply.go:195`, `:230`, `definition.go:125`, `evaluation.go:261`, `load.go:162`, `:171`,
`projection_contracts.go:136`) gain the list. *Rejected:* allowing cooldown and every-N. A held entry saves no new
record, so the deadline would count from some later write, a rule nobody could state simply.

**D2. One field: the pending due time.** `MatchState` gains `DeadlineDue time.Time` (`deadline_due`, omitted when
zero). A recorded entry of a deadline rule sets it to `now + deadline`. A while-true match and a recovery keep it, an
exit clears it, and running `on_deadline` clears it. A firing is current only when it names this exact due time and
the record matches. *Rejected:* the target shape's "deadline fired" flag beside `Iteration` or `TransitionAt`. Those
two fields move on recovery (Context), and the flag answers only one of the two questions the due time answers.

**D3. Arming.** When an evaluation records an entry of a deadline rule, the processor publishes one schedule before
`on_enter` runs. It goes to `rule-deadline.<pack>.arm.<rule>.<entity>`, targets `rule-deadline.<pack>.due.<rule>.<entity>`,
and falls due at `DeadlineDue` rounded up to the next whole second (never early, probe §2). The body is
`{"rule_id","entity_id","due"}`. That is a fixed private format, not a polymorphic payload, so it needs no
`BaseMessage`. The subject is checked with the KV key validator before the publish. A failed publish is a transient
failure before any action. Nothing runs and nothing is saved, the entity path retries it as it does any such failure
(`entity_input.go:388-406`), and the next write enters again. A retry reuses the evaluation's time, so it publishes
the same due time, which replaces the earlier schedule (§3). An exit sends nothing. *Rejected:* arming after the save,
where a failed publish would lose the deadline with the entry already recorded; and purging on exit, which the ruling
excludes.

**D4. Stream and consumer.** At `Start`, a pack with an entity input ensures `RULE_DEADLINES` and binds its consumer.
The stream is shared by every pack on the server: subjects `rule-deadline.>`, file storage, limits retention,
`AllowMsgSchedules`, `MaxMsgsPerSubject: 1`, `MaxAge` 744 h (the longest deadline plus a day), `MaxBytes` 1 GiB,
and discard-old (discard-new is refused, §4). The first token is not `rule`, so a stream that an operator derives
from a `rule.*` output (`config/streams.go:64`) cannot overlap it. Each `arm` and `due` subject holds one message,
so the stream holds at most two messages per rule and entity. The consumer is durable, named `rule-<pack>-deadline`,
filtered on `rule-deadline.<pack>.due.>`. It delivers all, so firings stored while the pack was down are read. It acks
explicitly with the default ack wait and heartbeat, has no delivery limit, and is bound in `input.go` through the same
heartbeat delivery and live-delivery cap. *Rejected:* binding only while the live set holds a deadline rule. `ApplyRules`
has no context for the I/O, and a hot-added deadline rule would have no reader.

**D5. A firing.** It is decoded (a body that does not decode is terminated and declared) and runs on its entity's lane:

1. It is stale (acked, counted) when its rule is absent, disabled, has no deadline, or no longer matches the entity
   ID; when the entity or the record is gone; or when the record is not matching or its `DeadlineDue` differs.
2. When the entity's current revision is above the record's `SourceRevision`, the record may predate an exit that the
   entity path has not yet evaluated, as after a restart. The firing then waits: a transient failure before any
   action, delivered again after 5 s (`input.go:31`).
3. Otherwise it fires (D6).

With cooldown and every-N refused (D1), every evaluation of a deadline rule that is not a replay saves its revision
(`evaluation.go:146-171`), so a firing waits only until the entity path has evaluated the entity's current revision.
*Rejected:* evaluating the rule from the firing. That would be a second entry point into entity evaluation, and a
firing that ran before the restart replay would run `while_true` where the replay runs recovery.

**D6. Running `on_deadline`.** A new kind, `fireDeadline`, gets the exit's gates: no cooldown, no every-N, no
`FiredAt` stamp, with caps and `when` applied (`fire.go:117-130`). The handlers get the entity as read and the record
as state. The record is saved with `DeadlineDue` cleared, behind the revision check, after the actions (ADR-111
Decision 4). The firing is settled by `decide` and announced like any firing (`message_path.go:160`). A second copy of
a firing finds the due time cleared and is stale. A crash after the actions and before the save runs them again
(at least once, as for every list).

**D7. Hot reload.** A firing reads the live set when it runs. A removed, disabled or deadline-free rule makes it stale.
An edited deadline length leaves pending timers due at their old time. Adding a deadline to a rule arms only later
entries. These limits are documented, not handled.

**D8. What `on_deadline` may run.** Any action `on_enter` may run. The engine's only timer behaviour is to run the
author's list once. It re-dispatches nothing itself, so ADR-111 Decision 4 holds. *Rejected:* an allow-list. The
engine cannot tell a report from a re-dispatch by action type, since `publish` does both.

**D9. Signals.** `semengine_rule_deadlines_total{pack_id,status}` counts timers, with status `armed`, `fired`,
`stale` and `waiting`. Arm, read and save failures use the existing entity failure reasons. A stale drop is counted
but not logged, because it is the normal way a deadline is cancelled.

## Risks / Trade-offs

- A stream eviction (age or size) drops a pending timer silently (§4). The bounds are set far above need, and this is
  documented.
- The processor and the server compare wall clocks. A clock skew shifts the firing, and this is not promised.
- A server down for more than a day across a due time may expire the timer before it fires. This was not probed and is
  documented.
- A firing for a damaged entity, or one whose evaluation keeps failing, waits until a later write is evaluated. It is
  counted as `waiting`.
- `AllowMsgSchedules` cannot be turned off once set (§4, *source*). The stream is new, so nothing existing changes.

## Testing

Generated check: rapid histories of matching and non-matching writes, recoveries, firings and duplicate firings,
driven through the record step and the firing decision against a reference model of the ruling. A firing runs
`on_deadline` exactly when the latest recorded entry's due time matches, no exit has been recorded since, and that
entry has not fired. Named witnesses run first. Integration tests run against a real server: arm then fire; exit then
a stale drop; re-entry fires once at the new due time; an injected duplicate is dropped; a restart with an exit made
while the pack was down fires nothing; a restart with no change fires once; a failed arm runs no `on_enter`; the
stream's configuration. `Load` tests cover every D1 refusal.

## Migration Plan

New fields and a new stream, with nothing to migrate. semteams adds its rule when it adopts this release.

## Open Questions

None open. D1-D9 carry recommendations for the judge.
