# merge-gate

## MODIFIED Requirements

### Requirement: The merge check is ateam review gate at the pin

`scripts/merge-check.sh` SHALL only run `ateam review gate` (`ATEAM`, else `ateam` on `PATH`) with its arguments;
`task merge:check -- <n>` calls it. At the pinned release the gate checks: the `main` rules require every
check in `ATEAM_REQUIRED_CHECKS` with up-to-date on; a non-draft code pull request has both attestation lines with
`(model, effort)`, a reviewer not weaker than every implementer, and an approving record no later code commit
follows; no open `class:flake` issue it leaves open.

#### Scenario: Wrapper passes the exit status through

- **WHEN** `scripts/merge-check.sh 7` runs with `ATEAM` naming a program that exits 0, 1 or 2
- **THEN** the script exits with the same status, having passed `review gate 7` to the program

#### Scenario: Record missing at the head

- **WHEN** a non-draft code pull request's latest review record names an earlier commit and a later commit changed
  a code file
- **THEN** the gate fails naming the commit the record covers and the one it does not

#### Scenario: Documents-only pull request

- **WHEN** every changed file ends in `.md`, or in `.yml`, `.yaml` or `.json` under `openspec/`, and none is under
  `.claude/agents/`, `.agents/contracts/`, `.agents/skills/review-pr/` or `.claude/skills/review-pr/`
- **THEN** the review check passes without reading the attestation lines
