# Proposal: protocol-1213-realism-filter

Approved-by: Coby Leuschke (2026-12-29) sha256:f9e84d62c345

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: the change is the
shared protocol's text on what is filed and where an open issue sits, one sentence of the reviewer contract, one rule
row, and two stale lines that name `backlog`. Closes #1213.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. The filter itself is the owner's
decision of 2026-12-29 (#1213); these are the choices it leaves open.

- **The filter is three questions, applied by whoever would file and checked in review.** Who hits it (a named
  consumer, or an operator doing something routine), what it costs them (a wrong answer, a lost write, a hang, or a
  start that fails without a clear message), and why now (the fix would break a consumer, or a consumer is waiting).
  Recommended: that wording, as a rule a reviewer applies. Other option: a required section in every issue body,
  checked by a script.
- **It narrows the two rulings on #212.** Those say every defect in this repository is filed. Recommended: a defect
  that fails the filter gets one line where it was found and no issue; an issue filed for it is a review finding.
  Other option: keep filing everything and only close faster.
- **A loud refusal at start is not a cost.** Recommended: a value that the program or the NATS server refuses at
  start in clear words is not a defect to file, even when an earlier check could have caught it. This ends the run of
  issues that compare our stream checks with the server's. Other option: keep filing those as low.
- **Tests and tooling pass only on a real failure.** Recommended: a fault in a test, in CI or in tooling is filed when
  it has failed a run or blocks a merge, not when it could. Other option: no filter for tests and tooling.
- **`backlog` takes no new issue.** Recommended: an open issue sits in a release milestone, in `later` with a comment
  naming the event it waits for, in `tests and tooling` or in `tier-2`; anything else is closed with its reason. The
  eight issues still in `backlog` stay until the owner places each. Other option: keep `backlog` as a bucket.
- **A whole-repository review's record is closed when its tag ships.** Recommended: yes; it lists what it did not
  file under "Exceptional edges", and no list of unfiled findings is carried from one record to the next. Other
  option: keep one record open as the home for unfiled findings, as #918 was.

## Why

75 issues were open on 2026-12-01 and 120 on 2026-12-29. 57 of the 120 were filed in the last two weeks, most of them
low findings of the six whole-repository reviews of 2026-12-23 to 2026-12-28, placed in `backlog`. About 13 compared
our stream checks with what the NATS server refuses. The owner's words of 2026-12-27 on reviews ("a healthy reality
filter ... if we are chasing exceptional edges we might never get to mvp") were in review briefs only. Applying the
filter by hand on 2026-12-29 left 73 open (#1213 has the list of what was closed, folded and moved).

## What changes

- `.agents/protocol.md`: "File" carries the filter and where an open issue sits; "What gates a release" names the
  buckets as they are now and says what a whole-repository review files.
- `.agents/contracts/semengine-reviewer.md`: an unfiled defect is a finding only when it passes the filter.
- `AGENTS.md` and `.agents/rules-index.md`: the row that cites #212 carries the filter. `AGENTS.md` is 23,962 bytes
  after the edit, against its 24,000-byte limit.
- `docs/repository-map.md` and the `semengine-status` skill: two lines that name `backlog` as a place for new work.

## Impact

Documents and agent instruction files only; no Go, spec or contract-line change. `AGENTS.md`, the contracts and the
skill are agent instruction files, so the pull request takes a code review. No other open pull request touches these
files.
