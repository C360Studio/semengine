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
Restart preserves a pending deadline while its schedule or fired message remains available (Risks). Non-goals:
deadlines on message or cron rules; repeating deadlines; cancelling by deleting timers; semboids' tick-counted
linger, which stays in semboids.

## Decisions

**D1. Rule shape.** `Definition` gains `Deadline string` (`deadline`) and `OnDeadline []Action` (`on_deadline`).
`Load` refuses, enabled or not, naming the field: a deadline that is not a Go duration from 1 s to 720 h; one field
without the other; either field on a cron rule or on a rule with no `entity.pattern`; and a deadline with a `cooldown`
or with `fire_every_n_events` above 1. `on_deadline` actions are checked like `on_enter`'s. All seven places that walk
the action lists (`apply.go:195`, `:230`, `definition.go:125`, `evaluation.go:261`, `load.go:162`, `:171`,
`projection_contracts.go:136`) gain the list. *Rejected:* allowing cooldown and every-N. A held entry saves no new
record, so the deadline would count from some later write, a rule nobody could state simply.

**D2 and D3. The pending deadline and arming** (judge ruling, PR #828 comment 7329936262):

> Store one optional pending deadline in the match record, containing the entering entity revision and the unrounded
> due time. Include both in the scheduled body. On entry, publish the schedule before running any entry action. Round
> up only the time sent to the server. While-true and recovery preserve the pending pair. Exit and a completed deadline
> clear it. A firing must match both stored values. A missing pending value, including in an older record, means there
> is nothing to fire. Add a named history in which re-entry has the same due time as the prior entry. Deliver the prior
> firing first and verify that it leaves the new entry pending.

`MatchState` gains `PendingDeadline` (`pending_deadline`, omitted when absent): the entering entity revision and the
due time, `now + deadline`. The schedule goes to `rule-deadline.<pack>.arm.<rule>.<entity>`, targets
`rule-deadline.<pack>.due.<rule>.<entity>`, and is sent to the server rounded up to the next whole second (never
early, probe §2). The body is `{"rule_id","entity_id","entity_revision","due"}`, a fixed private format, not a
polymorphic payload, so it needs no `BaseMessage`. The subject is checked with the KV key validator before the
publish. A failed publish is a transient failure before any action: nothing runs and nothing is saved, the entity path
retries it as it does any such failure (`entity_input.go:388-406`), and the next write enters again. A retry reuses the
evaluation's time and revision, so it publishes the same pair, which replaces the earlier schedule (§3). An exit sends
nothing. *Rejected:* the due time alone (two entries can share one: enter at 12:00 with 10 minutes, exit, shorten the
deadline to 5 minutes and re-enter at 12:05); `Iteration` or `TransitionAt`, which recovery moves (Context); arming
after the save, where a failed publish would lose the deadline with the entry already recorded; and purging on exit,
which the ruling excludes.

**D4. Stream and consumer** (judge ruling, PR #828 comment 7329936262):

> Start the deadline input for each pack with an entity input. Verify that the live stream supports the declared
> subjects, scheduling and retention settings before accepting work. Fail Start with the conflicting setting if an
> existing stream cannot meet that contract. Starting without deadline rules, then applying the first one and
> observing its firing on a later entry, proves the reason for the binding.

`EnsureStream` returns a stream that already exists without applying the requested configuration
(`natsclient/stream.go:174-182`), so `Start` reads the live stream's configuration and checks it. The declared
stream is shared by every pack on the server: subjects `rule-deadline.>`, file storage, limits retention,
`AllowMsgSchedules`, `MaxMsgsPerSubject: 1`, `MaxAge` 744 h, `MaxBytes` 1 GiB, and discard-old (discard-new is
refused, §4). The first token is not `rule`, so a stream that an operator derives from a `rule.*` output
(`config/streams.go:64`) cannot overlap it. Each `arm` and `due` subject holds one message, so the stream holds at
most two messages per rule and entity. The consumer is durable, named `rule-<pack>-deadline`, filtered on
`rule-deadline.<pack>.due.>`. It delivers all, so firings stored while the pack was down are read. It acks explicitly
with the default ack wait and heartbeat, has no delivery limit, and is bound in `input.go` through the same heartbeat
delivery and live-delivery cap. *Rejected:* binding only while the live set holds a deadline rule. That would add
broker I/O and rollback to every rule-set switch, and `ApplyRules` has no context for it.

**D5. A firing** (judge ruling, PR #828 comment 7329936262). A body that does not decode is terminated and declared.
The decoded firing runs on its entity's lane:

> Decide from one selected rule per delivery. A confirmed absent entity or record, an ineligible rule, a nonmatching
> record or a different pending pair settles stale. A failed read follows normal error settlement. For an otherwise
> current firing whose entity revision is ahead of the record, run no action, count waiting, and return delayed
> redelivery using the existing five-second delay. Release the lane immediately. Each delivery checks again. An
> evaluation that keeps failing can leave the firing waiting until retention removes it. Prove both orders with a
> newer entity revision: a still-matching write lets redelivery fire once after catch-up, and an observed exit makes
> it stale. Assert a wait before catch-up. Inject the old firing when testing stale settlement after re-entry, since
> replacing a schedule can prevent the old firing from being delivered at all.

An ineligible rule is one that is absent, disabled, has no deadline, or no longer matches the entity ID. "Ahead of
the record" means the entity's current revision is above the record's `SourceRevision`. The delay is
`transientRetryDelay` (`input.go:31`). With cooldown and every-N refused (D1), every evaluation of a deadline rule that
is not a replay saves its revision (`evaluation.go:146-171`), so the wait ends once the entity path has evaluated the
entity's current revision. A current firing that is not ahead fires (D6). *Rejected:* evaluating the rule from the
firing. That would be a second entry point into entity evaluation, and a firing that ran before the restart replay
would run `while_true` where the replay runs recovery.

**D6. Running `on_deadline`.** A new kind, `fireDeadline`, gets the exit's gates: no cooldown, no every-N, no
`FiredAt` stamp, with caps and `when` applied (`fire.go:117-130`). The handlers get the entity as read and the record
as state. The record is saved with the pending deadline cleared, behind the revision check, after the actions (ADR-111
Decision 4). The firing is settled by `decide` and announced like any firing (`message_path.go:160`). A second copy of
a firing finds no pending deadline and is stale. A crash after the actions and before the save runs them again (at
least once, as for every list).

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

Retention and clocks (judge ruling, PR #828 comment 7329936262):

> Restart preserves a pending deadline while its schedule or fired message remains available. The 744-hour age limit
> exceeds the longest configured wait by 24 hours. That difference is headroom for a 720-hour timer, not an outage
> threshold. Age and size bounds limit what can be recovered. The 1 GiB limit is shared across packs. The integration
> test checks the live settings and observes a short schedule firing within retention. We promise no recovery after
> expiry, no precise expiry-versus-fire ordering on a long restart, and no cross-clock timing bound. Whole-second
> rounding avoids truncating the requested instant on aligned clocks.

- A firing for a damaged entity, or one whose evaluation keeps failing, waits until a later write is evaluated or
  retention removes it (D5). It is counted as `waiting`.
- `AllowMsgSchedules` cannot be turned off once set (§4, *source*). The stream is new, so nothing existing changes.

## Testing

Generated check: rapid histories of matching and non-matching writes, recoveries, firings and duplicate firings, driven
through the record step and the firing decision against a reference model of the ruling. The model checks stale, waiting
and fired outcomes separately. A matching pending pair can fire only after the entity path has caught up. Named
witnesses run first, among them the same-due-time re-entry: the prior entry's firing, delivered first, leaves the new
entry pending.
Integration tests run against a real server:

- arm then fire; an injected duplicate is dropped; a failed arm runs no `on_enter`;
- re-entry: the old firing is injected and settles stale, and the new entry fires once at its due time;
- catch-up with a newer entity revision: a wait is asserted before catch-up, then a still-matching write lets the
  redelivery fire once, and an observed exit makes it stale;
- a restart with an exit made while the pack was down fires nothing, and a restart with no change fires once;
- the live stream's settings are checked, a short schedule fires within retention, and `Start` fails naming the
  setting when an existing stream conflicts;
- a pack started with no deadline rules applies its first one, and a later entry fires.

`Load` tests cover every D1 refusal.

## Migration Plan

New fields and a new stream, with nothing to migrate: a record with no pending deadline has nothing to fire.
semteams adds its rule when it adopts this release.

## Open Questions

None open. D1-D9 carry recommendations for the judge.
