# Tasks: fix-799-integration-cap

Gates per step: `task verify` on a clean tree at its commit.

## 1. Approve

- [ ] 1.1 The owner, or a judge in hold-my-beer mode, approves the proposal.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [x] 2.1 Test first, seen to fail: `TestCIWorkflowPinned` expects 40 minutes for `integration`, and its planted
  workflow and limit cases use 40. Then `.github/workflows/ci.yml` sets `timeout-minutes: 40` on `integration`, with
  a comment giving the reason. Accept: `task test:tools` passes.

## 3. Land

- [ ] 3.1 After the approving review record: sync `openspec/specs/merge-gate/` and archive the change in one
  documents-only commit. Accept: `task spec:check`.
