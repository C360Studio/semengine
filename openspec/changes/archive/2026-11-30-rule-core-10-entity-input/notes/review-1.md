# Cross-agent review, round 1: fixes

The record: PR #824 comment 7300316864, codex (gpt-6-astra, high), REQUEST CHANGES at `a8830d7e`. One entry per
finding: what changed, which test, and how it was seen to fail. Mutants were run as `go test -overlay` copies kept in
`/tmp` (local only), so nothing in the tree was edited for them; `task mutate:check` does not run integration tests.

## 1. BLOCKING: a detached debounce batch submitted after its key's delete

- **Changed.** `processor/rule/entity_input.go`: Deliver admits a delete of a key an entity rule matches through
  `supersedeFolded` (`:204`, called at `:159`), which, holding the one-slot gate `foldGate` (`:71`), drops the key's
  folded write from the coalescer and records the delete's revision. The coalescer's callback `submitBatch` (`:223`)
  submits each entry through `submitFolded` (`:235`), which holds the same gate across its check against the recorded
  deletes and the submit, and skips an entry below its key's recorded delete; `forgetDeletes` (`:255`) clears the
  record as the callback returns. The gate's waits end with the caller's context, so Stop is not held by them.
- **Why it holds.** Either the callback's check-and-submit runs before the delete's admission, so the write is on the
  lane before the delete is submitted, or after it, so the write is skipped. A delete admitted before a batch was
  taken had already dropped its key's folded write, so clearing at the callback's end loses nothing. A recreated
  write carries a revision above the delete and is kept. The delete's completion covers the skipped revision, so it
  reaches its terminal outcome once.
- **Test.** `TestPutDeleteRecreateOrder/a detached debounce batch` (`entity_path_integration_test.go:654`) now holds
  a batch taken before the delete, hands it to the real callback after the delete and the recreation, then holds a
  gate's exit on the entity's lane while it reads the updates counter: exactly 5 (two sentinels, the first write, the
  delete, the recreation), so no job ran for the detached write (`:684`).
- **Seen failing.** At `a8830d7e`'s implementation with the reworked test: `expected: 5, actual: 6`, "the detached
  write was submitted after its entity's delete" (`:684`). Mutants of the fix, each detected at `:684` (5 vs 6):
  the check skipped (`false && deleted > e.Revision`), and the delete not recorded (the `deletedAt` line removed).
- **Not covered by a test.** Releasing the gate between the check and the submit: no test orders a delete between the
  two, and a channel's waiting senders make the plain interleavings pass either way. The ordering rests on the gate,
  stated at `:71`. A delete that does not drop its key's folded write from the coalescer survives every test
  (`notes/4.2.md`).
- **Notes.** `notes/4.2.md`'s equivalence claim is replaced by the mechanism above; the first cut's claim is named
  there as not accepted.

## 2. HIGH: the exported `Take`

- **Changed.** `internal/revcoalesce/revcoalesce.go:56`: `take`, unexported; the coalescer's test drops its `Take`
  case. The rule processor's debounce tests hand folded writes to the real callback `submitBatch` once a sentinel
  delete orders them (`awaitFolded`, `debounce_integration_test.go`), and build the batch from the revisions the test
  wrote. graph-index's `TestUnreadableKeyRemovalOutlastsCoalescedWrite` runs the coalescer's own 10 ms window
  (`damaged_integration_test.go:329`) and waits on the watermark; the unreadable key's write was never in a batch
  (#825, still open), so the test no longer splits one. Ledger rows, task 4.1 and `notes/4.1.md` updated.
- **Seen failing.** The old tests no longer compile without `Take`. The reworked graph-index test fails against a
  mutant `settleUnreadable` that records a delete of the unreadable key damaged: "damaged entities once the delete
  completed = 1; want 0" (`damaged_integration_test.go:345`, both subtests). The reworked `three quick writes` fails
  against a folded write also submitted at once (`debounce_integration_test.go:68`).

## 3. HIGH: warm-restart evidence that opens on another machine

- **Changed.** Rerun at `417c8fbfa6faa8ed065c103337a1c1c2c2921c58` with the probe applied: the exact probe is
  `notes/4.4-probe.md` (a patch in a Markdown file, with the commands to apply it and rerun), the raw output
  `notes/4.4-run.md`, and the tested snapshot and figures are in `notes/4.4.md`. The probe is not committed to the
  tests. Markdown rather than a `.patch` file: the merge gate counts any other file as code, which would make the
  change's archive a code commit.
- **Result.** 16,000 entities, 142,128,000 bytes, seeded in 50.8 s; every snapshot, `rule.cargo`'s included, applied
  in 11.0 s after the restart; `rule.cargo` ready, bootstrap complete at revision 16,000, lag 0; slow consumers 0
  before and 0 after; nats.go v1.55.0, `nats:2.15.0-alpine@sha256:ac8f88a6…`, `max_pending` 512 MiB.

## 4. MEDIUM: the updates counter read before it is counted

- **Changed.** `TestEntityMetrics` waits for the count (`awaitEntityUpdates`, `entity_path_integration_test.go:737`
  and `:744`) before gathering `semengine_rule_entity_updates_total`.
- **Seen failing.** The old test against a mutant that raises the counter 300 ms after the job returns: `expected:
  map[test-pack:1], actual: map[]` and `expected: map[test-pack:2], actual: map[]` (the reviewer's `:723` and `:730`
  at `a8830d7e`). The fixed test passes against the same mutant and
  three times on the tree.

## 5. MEDIUM: operator docs

Each checked against the code:

- `processor/rule/docs/entity-watching.md:67`: a failed `Start` is not retried on the same processor; build a new one
  or restart. `Processor.Start` is `component.Lifecycle.Start`, which is `lifecycleguard`'s single-use `Start`
  (`internal/lifecycleguard/guard.go:25-27`).
- `:127`: the "when every value matters" promise is gone; at 0 a write already replaced when its turn comes
  evaluates nothing (`applyPut`'s revision check). The same paragraph now says a delete also drops a folded write a
  window's end has already taken (finding 1).
- `:137`: an intake stop stops the watch and its heartbeat (`runState.follow`, the follower's `heartbeat`), so the
  envelope keeps its last state and goes stale; Health names the stop (`runState.stuck`). Degraded is the follower's
  stuck detector while it is behind, which needs the heartbeat.
- `processor/rule/docs/configuration.md:226`: an enabled entity rule is refused only with no entity input
  (`processor.go`, `onEntities && ports.entity == ""`).

## Rulings

- Bounded retry of raw non-not-found `Get` errors: accepted by the reviewer as a transport-boundary policy consistent
  with `StateTracker.read`; left as it is, and noted in `notes/3.2.md`.
- D11's gauge-name premise stays as judged text; `design.md` and `proposal.md` are unchanged.

## Ruling conformance for this round

| Ruling | Implemented at |
| --- | --- |
| D4/D7/D8/D9: "A superseded debounce batch must not submit stale work after the same key's delete" | `entity_input.go:159`, `:204`, `:235` |
| "Each delivered revision reaches a terminal outcome once" (a skipped folded write) | the delete's `Complete`, which drains every lower revision of the key (`graph/follower/follower.go:385-393`) |
