---
name: loop-supervision
description: >-
  Six questions for work that repeats or retries until it reaches a goal or is stopped. Use when adding a retry
  driver, an agent or task loop, a workflow with attempts, or a simulation or polling loop that something else
  supervises.
---

# Loop supervision

Start from the loop the user names. A loop here is any work that runs again until it reaches a goal or is stopped.
Supervising it means something other than the loop can tell where it is, whether it is getting anywhere, and how it
ended. Answer the six questions in the design, before the code.

The rule behind questions 3 and 4 is [ADR-111](../../../docs/adr/111-durable-execution-primitive.md), Decision 1:
read it rather than restate it here.

## The six questions

1. **What is the goal, and is it written down as a fact?** A goal that lives only in the actor's code cannot be checked
   by anyone else. Declare the loop as a `pkg/lifecycle` workflow: a `Transitions` table whose terminal phases (for
   example `completed`, `failed`) have no out-edges (`pkg/lifecycle/transitions.go`). The goal is then the condition
   of the rule that moves the entity to its end, on a triple the entity carries:

   ```json
   {"conditions": [{"field": "survey.coverage", "operator": "gte", "value": 0.95}],
    "on_enter": [{"type": "lifecycle_complete", "workflow": "survey"}]}
   ```

2. **Who measures the result, and is it someone other than the actor?** A value the actor reports about its own
   work is a claim. A value someone else observed is a measurement. Say which each one is. Every statement in the
   graph carries the source that wrote it, and the sources in `graph/sources.go` are reserved: no stream producer can
   write under the rule processor's or the lifecycle manager's name. A measurer that writes its result under its own
   source lets every reader tell the two apart.

3. **What is the bound, and is it a fact a rule can read?** Store both the attempts used and the attempts allowed.
   An action's `max_iterations` is its firing cap: absent means 3, and failed attempts count. The rule processor
   stores each action's count in the rule's record, and the cap in the rule itself
   (`processor/rule/docs/state-tracking.md`, "The firing cap"). When the cap stops an action, a metric rises, a
   warning is logged, and, with triple writes on, the first skip adds `rule.action.capped` to the entity, so the trip
   is loud and another rule can react to it. A guard can also compare how many times the rule has entered for this
   entity, `$state.iteration`, with the rule's own `max_iterations`, `$state.max_iterations`. An action with no `id`
   gets a new cap key when its body is edited, which starts its count again, so a hot reload that changes such an
   action also resets its bound; give it an `id` to keep the count. A bound the product keeps itself is a field on its
   participant tagged `operator_writable`, such as `"set": {"retries": {"op": "increment"}}` on
   `lifecycle_transition` (`processor/rule/docs/actions.md`), never a phase.

4. **How can it end?** It succeeded, it failed on its own, or something outside stopped it. Each ending is a terminal
   phase with a recorded reason. `lifecycle_complete` moves the entity to the first terminal phase its phase has an
   edge to; `lifecycle_fail` moves it to `failed` and keeps the `reason` (`pkg/lifecycle/manager.go`, `Complete` and
   `Fail`). An outside stop is a `Manager.Transition` called with `lifecycle.TransitionSourceOperator` and a note.
   `Manager.History` returns the retained transitions, the latest 64, each with who triggered it and its note; it is
   an operator's window, not a full audit log. Take the reason from a fixed set where you can. Shared names for phase
   categories, outcomes and end reasons are open, in C360Studio/semvocab#46; until then the product writes its own.

5. **What notices when it stops making progress?** Give it a deadline, or a check on the measurement. A rule's
   `deadline` runs `on_deadline` once if the entity still matches after that long, and leaving the condition first
   cancels it (`processor/rule/docs/deadlines.md`):

   ```json
   {"entity": {"pattern": "acme.*.survey.run.*.*"},
    "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "searching"}],
    "deadline": "30m",
    "on_deadline": [{"type": "lifecycle_fail", "workflow": "survey", "reason": "no progress in 30m"}]}
   ```

   A loop that moves between phases resets this timer at every entry. When repeated entries are themselves the
   stall, the firing cap of question 3 is the check. A check that is due on the clock rather than on a change is a
   cron rule (`processor/rule/docs/conditions.md`, "Cron rules").

6. **Does anything read the facts it records?** A fact with no reader is not supervision. Name the reader of each
   fact: a rule that matches it, an operator view, a test. The cap fact has one: a second rule matching
   `rule.action.capped` runs when the first rule is capped (`TestCapFactFiresSecondRule`, `processor/rule`).

## What it points at

- **State:** `pkg/lifecycle` is the state machine: declared phases, a transitions table, terminal phases, and a
  transition record. A rule asks it to change phase with `lifecycle_transition`, `lifecycle_complete` or
  `lifecycle_fail`; rules never keep their own copy of the phase.
- **Bounds:** the per-action firing cap, loud when it trips.
- **Time:** the deadline timer, and cron rules for checks on a schedule.
- **Shared meanings** for phase category, outcome and end reason: open, C360Studio/semvocab#46.
- **The guarantee behind all of it,** "a loop built from rules either ends or fails loudly": open, #704. Nothing
  checks it yet. `Transitions.Validate` does not check that a terminal phase can be reached, and no load-time check
  proves a rule loop is bounded.

## Before you add a loop

- [ ] Is the goal a condition on a fact, and is the end a declared terminal phase?
- [ ] Is each measured value labelled as a measurement or as the actor's claim?
- [ ] Are the attempts used and allowed both stored where a rule can read them, and does a trip leave a fact?
- [ ] Can it end three ways, each with a recorded reason?
- [ ] What fires when it stops making progress: a deadline, a cap, or a scheduled check?
- [ ] Who reads each fact it records?

## See also

- [orchestration-check](../orchestration-check/SKILL.md): which part of the system owns the loop's state and work.
- [entity-or-bucket](../entity-or-bucket/SKILL.md): a fact a rule must react to belongs on the entity.
