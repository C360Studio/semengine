# Proposal: cleanup-case-table-997

Approved-by: Coby Leuschke (2026-12-15) sha256:f136800738b6

Track: `quick`: agent guidance and testing guide text; no spec Requirement, capability, command or CI change.
Closes #997. The owner decided the direction on 2026-12-14: one ruled table per class, lanes skip the proposal loop,
review stays. This settles how. A *class* is one rule applied to many places; a *lane* is one pull request of it.

## Why

Four lanes of the test-deadline clean-up opened within three hours. Each listed its sites in a proposal, and each was
refused for cases an earlier lane had met. That milestone's proposals drew 19 refusals against 16 approvals.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The table of cases for waits in tests.** Recommended: the table below becomes the rule in `docs/testing.md`. Cost:
  a test that hangs is reported only when the package's time limit ends (5 or 10 minutes), as today. Other option:
  only the issue's five cases; the added ones (durations, child processes, "nothing arrives") then come back as questions.
- **Where a table lives and who rules it.** Recommended: in the guide that holds the rule. The first lane's proposal
  carries it, with an example and a count per case; you approve it, or a judge in hold-my-beer mode. Cost: a wrong row
  reaches every later lane. Other option: on the issue, where nothing ties an approval to the exact text.
- **What a later lane carries.** Recommended: no OpenSpec change. Its description links the table, gives the count per
  case and names each place left as it was; the code review checks every place. Neither `task spec:check` nor the
  merge check requires a change. Cost: you first see a lane at review. Other option: one shared change with a task per
  lane, which stays open on `main` between merges and which every lane edits.
- **When a lane still asks.** Recommended: a place that fits no case is one question on the pull request, for you or a
  judge, and the answer becomes a row. A lane that also changes a check, a spec or product behaviour writes a proposal
  for that part only. Cost: #988 and #994 each still need that short proposal, as both may change the check. Other
  option: no proposal even then, which lets a check change unruled.
- **Who keeps lanes in order.** Recommended: each later issue gets a `Depends on: #<first>` line. `ateam state next`,
  which the coordinator already runs, skips it until the first closes; then the rest may run together. The developer
  confirms the merge before claiming and reads the first lane's rulings and review findings; the reviewer checks both.
  Cost: later lanes wait for one merge. Other option: the developer's check alone, which nothing enforces.
- **#994 goes before #988.** Recommended: they share the table and the check, and #994 has fewer places. I add the
  line to #988. Other option: #988 first.
- **What leaves `AGENTS.md`.** It has 2 bytes free. Recommended: drop three passages that repeat its own rule rows (two
  on hold-my-beer mode, one on sister repositories). No rule goes. Other option: name other text to cut.

## The table

| The wait | The form it takes | Example |
| --- | --- | --- |
| Work that must finish | The test's context, no limit | `probe.Await(t.Context(), ...)` |
| The call adds its own short limit to a context without one, or refuses it | One hour from the test's context | a direct JetStream call; `FlushWithContext` |
| The call takes a duration | Its context form, else one hour; a helper is changed once, inside | `ReadyForConnections(time.Hour)` |
| Cleanup, in `t.Cleanup` or a `defer` | Keeps a short limit, from `context.Background()` | a deferred `Stop` |
| The limit is what is tested, or a fake clock runs | Stays, with `// Own deadline: <reason>` | `Close` must end with its context |
| A short wait shows that nothing arrives | Stays; marked where the check counts it | no second message in 200 ms |
| The product's own limit, whatever the context | Stays; set to an hour only if it would let wrong code pass | KV store's 5 s; `Close`'s 30 s drain |
| A child process | `prochost.Start`, `Wait(t.Context())`, an exit code only a finished helper returns | the cycle-refusal test |

## Impact

`docs/testing.md`, the protocol, the SemEngine developer and reviewer contracts, the rules index, `AGENTS.md`: a code
pull request for review. #1009 and #1011 also edit `docs/testing.md`; whichever merges later merges `main`.
