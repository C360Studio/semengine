# Design: adopt-ateam-v061

Line numbers are on base `fc5b464e` unless a file is marked "v0.6.1" (ateam's source at that tag).

## Context

- **Pin sites.** `Taskfile.yml:13`, `.agents/ateam.json:3`, `.github/workflows/ci.yml:63,107`,
  `.github/workflows/merge-check.yml:64,107`, twelve lines of `internal/harness/toolcheck/mergegate_test.go`,
  `.agents/README.md:117`, `openspec/specs/harness-boundaries/spec.md:1081`. `TestAteamPinParity` compares them.
- **Template files.** `TestAteamTemplatesUnchanged` runs the pinned `ateam init` into an empty directory and requires
  every file it writes to be byte-identical here, except the paths in `semengineOwned`
  (`internal/harness/toolcheck/ateamtemplates_test.go:35`). Between v0.4.13 and v0.6.1, init changes twelve files we
  do not own, adds the `cleanup` skill with two adapters, and stops writing `.agents/skills/handoff/t3-card.html`.
- **The merge check is the pinned binary.** `scripts/merge-check.sh:22` runs `ateam review gate`. At v0.6.1 the gate
  calls a name a document when it ends in `.md`, or is a `.yml`, `.yaml` or `.json` file under `openspec/`, and is
  not an agent instruction file: `AGENTS.md` or `CLAUDE.md` at any depth, `.agents/protocol.md`,
  `.agents/rules-index.md`, or a name under `.claude/agents/`, `.agents/contracts/`, `.agents/skills/` or
  `.claude/skills/` (v0.6.1 `internal/review/gate.go:898`). At v0.4.13 only `.claude/agents/`, `.agents/contracts/`
  and the two `review-pr` skill directories were excepted.
- **Four places state the old list.** `AGENTS.md:173`, `.agents/rules-index.md:120`, `.agents/protocol.md:224-230`,
  and the scenario "Documents-only pull request" at `openspec/specs/merge-gate/spec.md:281-285`.
- **A pointer with no target.** v0.6.1's `developer`, `reviewer`, `coordinator` and `judge` contracts each cite the
  protocol's section "Text read during work". Our protocol has no such section; ateam's template protocol does.
- **`CLAUDE.md`.** v0.6.1 `ateam doctor --check` reports: "CLAUDE.md: must only import AGENTS.md: exactly one line
  @AGENTS.md, at most one '# ' title line, otherwise blank lines". Ours has one sentence more.
- **Owned templates.** ateam's new `AGENTS.md`, `.agents/protocol.md`, `.agents/rules-index.md`, `.agents/README.md`,
  `preflight` skill and `openspec/config.yaml` templates rename `task spec:check`, `task test:spec` and
  `task mutate:check` to the `ateam` commands, and drop the benchmark rows. Our `Taskfile.yml` defines those task
  names, and we have no benchmark row.

## Goals / Non-Goals

- Goal: the pin is v0.6.1 everywhere, `ateam doctor --check` and `task verify` pass, and every statement about the
  merge check is true at the new pin.
- Non-goal: changing the review policy, the workflows beyond their install lines, or any rule of our own.
- Non-goal: working around C360Studio/ateam#778 (the five-second comment read) or #779 (placement notes).

## Decisions

### D1. Agent instruction files become code for review

- **A (recommended): accept the gate's new list and correct the four places.** A pull request that changes only
  `AGENTS.md`, `CLAUDE.md`, the protocol, the rules index or a skill needs both attestation lines and another
  agent's approving record. Cost: such a pull request can no longer merge on its author's word. It forecloses
  nothing; the owner can still approve a change in a comment the reviewer cites.
- **B: stay on v0.4.13.** No rule changes, and the stale-cache and placement-note fixes do not arrive.
- **C: wrap the gate so the old list still applies.** `scripts/merge-check.sh` would stop being "only `ateam review
  gate`", which the `merge-gate` spec forbids, and the board's review status would disagree with the check.
- *Adopter seam:* an agent that edits a skill or the rules file and does nothing else now sees `Merge check` absent
  until a review record exists. The protocol says so in the paragraph this change rewrites.

### D2. The protocol gains "Text read during work"

- **A (recommended): add ateam's paragraph to `.agents/protocol.md`, wrapped to our line length, and no rules row.**
  The contracts' pointer then resolves. The rule itself is contract text, as every other ateam contract rule is.
- **B: A, plus a row in `AGENTS.md` and `.agents/rules-index.md`.** It follows "a new agent-conduct rule adds a
  row" to the letter. `AGENTS.md` is 23,957 bytes against a limit of 24,000, so another row must be shortened.
- **C: add nothing.** Four contracts then cite a section that does not exist here.
- *Adopter seam:* nothing to do. An agent that never reads the paragraph still gets the rule from its contract.

### D3. Owned files take nothing else from the new templates

- **A (recommended): leave our `AGENTS.md`, protocol, rules index, agent profile, `preflight` and
  `openspec/config.yaml` as they are**, apart from D1, D2 and D5. `ateam doctor --check` passes on them.
- **B: rename our `task` aliases to the `ateam` commands as the templates do.** A wide edit for no behaviour change;
  the task names keep working and `scripts/verify.sh` uses them.
- *Adopter seam:* none.

### D4. `CLAUDE.md` is the title and the import

- **A (recommended): delete the sentence.** It restated what the import already does.
- **B: keep it.** `ateam doctor --check` fails, and `task verify` with it.

### D5. The judge contract's placement sentence does not apply here

v0.6.1's `.agents/contracts/judge.md:7` tells a judge to put an unplaced issue that is not a bug in a milestone
`Under consideration`, and defines a bug as ateam misbehaving. We have no such milestone (review round 1, R1).

- **A (recommended): keep ateam's file unedited and say in our protocol's hold-my-beer paragraph that the sentence
  does not apply.** A judge places an unplaced issue by the open milestones' descriptions and the release milestone
  rules (`.agents/protocol.md:22-29`), as it did at v0.4.13, and answers "cannot decide" when they do not settle it.
- **B: create an `Under consideration` milestone.** A third parking place beside `backlog` and `later`, one day
  after the queue was sorted into them.
- **C: edit the judge contract.** `TestAteamTemplatesUnchanged` fails; the file would have to become ours to keep.
- *Adopter seam:* a coordinator that hands a judge an unplaced issue changes nothing. The judge reads the protocol
  with its contract.

## Risks / Trade-offs

- The gate's rules are tested by ateam at the tag, not here. This change checks only that our four statements match
  the source line cited above.
- `.tools/bin/ateam` is shared by every worktree. Until a worktree merges `main`, its `task ateam:doctor` reports the
  pin mismatch. No claim is open besides this one.
- A reviewer started by an older binary fails v0.6.1's finish line. Requester and reviewer upgrade together.

## Migration Plan

1. Merge this pull request.
2. In each checkout: merge `main`, then `task tools:ateam`. The main checkout's six stale queue findings clear at
   its next `ateam state sync`.

## Open Questions

- None that blocks. Aligning `.agents/review-policy.json` with ateam's reference table is left to the owner.
